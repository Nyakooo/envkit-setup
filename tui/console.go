package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

type console struct {
	title        string
	tty          *os.File
	events       <-chan tea.Msg
	lines        []string
	partial      []byte
	scroll       int
	steps        []initStep
	showLog      bool
	showFailures bool
	finished     string
	notice       string
	stepLogStart int
	inputPrompt  bool
	active       int
	stepOffset   int
	failure      string
}

type initStep struct {
	name, status string
	reason       string
}

type consoleOutput []byte
type consoleDone struct{ err error }

func initializerSource(source string) (string, error) {
	const shellHandoff = "\n  enter_configured_zsh\n}"
	if strings.Count(source, shellHandoff) != 1 {
		return "", fmt.Errorf("内置初始化脚本的结束入口已变更")
	}
	// The standalone installer opens a login-ready shell. EnvKit keeps its own session.
	return strings.Replace(source, shellHandoff, "\n}", 1), nil
}

func startConsole(cmd *exec.Cmd, title string, width, height int, cleanup func()) (*console, error) {
	cmd.Env = append(os.Environ(), "TERM=dumb", "NO_COLOR=1", "GIT_PAGER=cat", "PAGER=cat", "ENVKIT_STEP_PROGRESS=1")
	tty, err := pty.StartWithSize(cmd, consoleSize(width, height))
	if err != nil {
		cleanup()
		return nil, err
	}
	events := make(chan tea.Msg, 24)
	go func() {
		defer close(events)
		defer cleanup()
		defer tty.Close()
		buffer := make([]byte, 8192)
		for {
			n, err := tty.Read(buffer)
			if n > 0 {
				events <- consoleOutput(bytes.Clone(buffer[:n]))
			}
			if err != nil {
				break
			}
		}
		events <- consoleDone{cmd.Wait()}
	}()
	return &console{title: title, tty: tty, events: events}, nil
}

func consoleSize(width, height int) *pty.Winsize {
	return &pty.Winsize{Cols: uint16(max(40, width-2)), Rows: uint16(max(10, height-6))}
}

func (c *console) next() tea.Cmd {
	return func() tea.Msg { return <-c.events }
}

func (c *console) appendOutput(chunk []byte) {
	c.partial = append(c.partial, chunk...)
	for {
		i := bytes.IndexByte(c.partial, '\n')
		if i < 0 {
			break
		}
		c.inputPrompt = false
		line := bytes.TrimSuffix(c.partial[:i], []byte{'\r'})
		if status, name, ok := strings.Cut(strings.TrimPrefix(string(line), "\x1eenvkit-step:"), "\t"); ok && bytes.HasPrefix(line, []byte("\x1eenvkit-step:")) {
			c.recordStep(status, name)
			c.partial = c.partial[i+1:]
			continue
		}
		for _, part := range bytes.Split(line, []byte{'\r'}) {
			c.lines = append(c.lines, consoleText(part))
			if c.showLog && c.scroll > 0 {
				c.scroll++
			}
		}
		c.partial = c.partial[i+1:]
	}
	partial := strings.TrimSpace(consoleText(c.partial))
	for _, suffix := range []string{":", "：", ">", "[Y/n]", "[y/N]", "?"} {
		if strings.HasSuffix(partial, suffix) {
			c.inputPrompt = true
			break
		}
	}
}

func (c *console) recordStep(status, name string) {
	switch status {
	case "notice":
		c.notice = consoleText([]byte(name))
	case "error":
		c.failure = consoleText([]byte(name))
	case "fatal":
		if c.failure == "" {
			c.failure = consoleText([]byte(name))
		}
	case "pending":
		c.steps = append(c.steps, initStep{name: name, status: "待执行"})
	case "running":
		for i, step := range c.steps {
			if step.name == name {
				c.active = i
				c.steps[i].status = "执行中"
				c.stepLogStart = len(c.lines)
				c.failure = ""
				return
			}
		}
	default:
		if c.active < len(c.steps) && c.steps[c.active].name == name {
			if label, ok := map[string]string{"success": "完成", "skip": "跳过", "failure": "失败"}[status]; ok {
				step := &c.steps[c.active]
				step.status = label
				if status == "failure" {
					step.reason = c.failure
					for i := len(c.lines) - 1; i >= c.stepLogStart; i-- {
						line := strings.TrimSpace(c.lines[i])
						if strings.HasPrefix(line, "curl:") || strings.HasPrefix(line, "E:") ||
							(step.reason == "" && strings.HasPrefix(line, "[!]") && !strings.Contains(line, name+" 失败（退出码")) {
							if step.reason == "" {
								step.reason = line
							} else if !strings.Contains(step.reason, line) {
								step.reason += " · " + line
							}
							break
						}
					}
				}
			}
		}
	}
}

func (c *console) progress(width, height int) []string {
	statusRows := min(4, max(1, height/3))
	var prompt []string
	if c.finished != "" {
		prompt = []string{"结果  " + c.finished}
		detail := c.notice
		if c.finished != "完成" && c.failure != "" {
			detail = c.failure
		}
		if failed, first := c.failedSteps(); failed > 0 {
			prompt[0] = fmt.Sprintf("结果  %d 项失败 · F3 查看原因", failed)
			if detail == "" && first.reason != "" {
				detail = first.name + " · " + first.reason
			}
		}
		if detail != "" {
			prompt = append(prompt, strings.Split(ansi.Hardwrap(detail, width, true), "\n")...)
		}
	} else if c.inputPrompt {
		current := *c
		current.lines = c.lines[c.stepLogStart:]
		current.scroll = 0
		prompt = current.visible(width, statusRows)
	} else if len(c.steps) > 0 && c.steps[c.active].status == "执行中" {
		prompt = []string{"正在执行  " + c.steps[c.active].name}
	}
	stepRows := max(0, height-statusRows-1)
	maxStart := max(0, len(c.steps)-stepRows)
	start := min(maxStart, max(0, max(0, c.active-stepRows+1)+c.stepOffset))
	end := min(len(c.steps), start+stepRows)
	lines := []string{fmt.Sprintf("状态    初始化步骤 · %d 项", len(c.steps))}
	if len(c.steps) > stepRows && stepRows > 0 {
		lines[0] += fmt.Sprintf(" · %d–%d", start+1, end)
	}
	for _, step := range c.steps[start:end] {
		lines = append(lines, ansi.Truncate(column(step.status, 8)+step.name, width, "…"))
	}
	if len(c.steps) == 0 && stepRows > 0 {
		lines = append(lines, "准备初始化…")
	}
	for len(lines) < height-statusRows {
		lines = append(lines, "")
	}
	for _, line := range prompt[:min(len(prompt), statusRows)] {
		lines = append(lines, ansi.Truncate(line, width, "…"))
	}
	for len(lines) < height {
		lines = append(lines, "")
	}
	return lines
}

func (c *console) failedSteps() (count int, first initStep) {
	for _, step := range c.steps {
		if step.status == "失败" {
			if count == 0 {
				first = step
			}
			count++
		}
	}
	return
}

func (c *console) failureLines() []string {
	var lines []string
	for _, step := range c.steps {
		if step.status != "失败" {
			continue
		}
		reason := step.reason
		if reason == "" {
			reason = "请按 F2 查看该步骤的执行日志。"
		}
		lines = append(lines, step.name, reason, "")
	}
	return lines
}

func consoleText(data []byte) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(string(data)))
}

func (c *console) visible(width, height int) []string {
	lines := c.lines
	if len(c.partial) > 0 {
		partial := c.partial
		if i := bytes.LastIndexByte(partial, '\r'); i >= 0 {
			partial = partial[i+1:]
		}
		lines = append(lines, consoleText(partial))
	}
	end := max(0, len(lines)-c.scroll)
	output := make([]string, 0, height)
	for i := end - 1; i >= 0 && len(output) < height; i-- {
		wrapped := strings.Split(ansi.Hardwrap(lines[i], width, true), "\n")
		for j := len(wrapped) - 1; j >= 0 && len(output) < height; j-- {
			output = append(output, wrapped[j])
		}
	}
	slices.Reverse(output)
	return output
}

func (c *console) key(message tea.KeyMsg, height int) {
	switch message.Type {
	case tea.KeyPgUp, tea.KeyPgDown:
		step := max(1, height-7)
		if message.Type == tea.KeyPgDown {
			step = -step
		}
		c.scrollBy(step)
	case tea.KeyEnter:
		c.send("\r")
	case tea.KeyBackspace:
		c.send("\x7f")
	case tea.KeySpace:
		c.send(" ")
	case tea.KeyCtrlC:
		c.send("\x03")
	case tea.KeyCtrlD:
		c.send("\x04")
	case tea.KeyCtrlU:
		c.send("\x15")
	case tea.KeyRunes:
		c.send(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, string(message.Runes)))
	}
}

func (c *console) scrollBy(step int) {
	if !c.showLog && !c.showFailures {
		c.stepOffset = min(len(c.steps), max(-len(c.steps), c.stepOffset-step))
		return
	}
	length := len(c.lines)
	if c.showFailures {
		length = len(c.failureLines())
	}
	c.scroll = min(max(0, length-1), max(0, c.scroll+step))
}

func (c *console) send(value string) {
	if c.tty == nil {
		return
	}
	c.scroll = 0
	_, _ = io.WriteString(c.tty, value)
}
