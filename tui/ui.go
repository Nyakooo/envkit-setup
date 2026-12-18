package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	envkit "github.com/Nyakooo/envkit-setup"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/creack/pty"
)

type checked struct {
	index  int
	result result
}
type checkTick time.Time
type queueClosed struct{}
type authorizationDone struct{ err error }

type model struct {
	ctx, scanCtx                   context.Context
	home, ubuntu                   string
	width, height, cursor, offset  int
	remaining, frame               int
	taskStarted                    time.Time
	setup, help, busy, authorizing bool
	rows                           []result
	queue                          map[int]string
	logs                           []string
	pending                        []int
	details, itemDetails           bool
	order                          []int
	selected                       map[int]bool
	failures                       map[int]string
	checks                         chan int
	forceRefresh                   bool
	console                        *console
	searching                      bool
	searchStart                    int
	searchInput, searchQuery       string
	searchMiss                     bool
	pendingG                       bool
}

func newModel(ctx context.Context, home, ubuntu string) *model {
	order := make([]int, len(catalog))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return softwareNameKey(catalog[order[i]].name) < softwareNameKey(catalog[order[j]].name)
	})
	return &model{selected: map[int]bool{}, failures: map[int]string{}, order: order, ctx: ctx, home: home, ubuntu: ubuntu, width: 95, height: 25, rows: make([]result, len(catalog)), queue: map[int]string{}}
}
func softwareNameKey(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'z' + 1 + (r - '0')
		}
		return r
	}, strings.ToLower(name))
}

func (m *model) Init() tea.Cmd { return m.scan() }

func (m *model) scan() tea.Cmd {
	if m.remaining != 0 {
		return nil
	}
	m.rows = make([]result, len(catalog))
	m.remaining = len(catalog)
	m.scanCtx = withManifest(m.ctx, m.forceRefresh, m.ubuntu)
	m.checks = make(chan int, len(catalog))
	for i := range catalog {
		m.checks <- i
	}
	close(m.checks)
	commands := []tea.Cmd{ticker()}
	for range 6 {
		commands = append(commands, m.checkNext())
	}
	return tea.Batch(commands...)
}

func (m *model) checkNext() tea.Cmd {
	select {
	case i, ok := <-m.checks:
		if ok {
			ctx := m.scanCtx
			return func() tea.Msg { return checked{i, check(ctx, catalog[i], m.home, m.ubuntu)} }
		}
	default:
	}
	return nil
}

func ticker() tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(t time.Time) tea.Msg { return checkTick(t) })
}

func nextEvent(events <-chan taskEvent) tea.Cmd {
	return func() tea.Msg {
		if event, ok := <-events; ok {
			return queuedEvent{event, events}
		}
		return queueClosed{}
	}
}

type queuedEvent struct {
	taskEvent
	events <-chan taskEvent
}

func (m *model) startTasks() tea.Cmd {
	clear(m.selected)
	clear(m.queue)
	clear(m.failures)
	plan := make([]taskPlan, 0, len(m.pending))
	for _, i := range m.pending {
		plan = append(plan, taskPlan{i, catalog[i], m.rows[i]})
		m.queue[i] = "排队"
	}
	m.pending = nil
	m.busy = true
	m.taskStarted = time.Now()
	events := make(chan taskEvent, 32)
	go executeTasks(m.ctx, plan, m.home, events)
	return tea.Batch(ticker(), nextEvent(events))
}

func (m *model) spinner() string {
	frames := [...]string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴"}
	return frames[m.frame%len(frames)]
}

func (m *model) taskStatus(state string) string {
	if m.busy && state != "排队" && state != "完成" && state != "失败" {
		return m.spinner() + " " + state
	}
	return state
}

func (m *model) log(line string) {
	line = ansi.Strip(line)
	line = strings.Map(func(r rune) rune {
		if r < ' ' || r == 127 {
			return -1
		}
		return r
	}, line)
	m.logs = append(m.logs, time.Now().Format("15:04:05")+"  "+line)
	if len(m.logs) > 50 {
		m.logs = m.logs[len(m.logs)-50:]
	}
}

func (m *model) confirm() tea.Cmd {
	if m.setup {
		m.pending = nil
		source, err := initializerSource(envkit.Installer)
		if err != nil {
			m.log(err.Error())
			return nil
		}
		dir, err := os.MkdirTemp("", "envkit-initialize-*")
		if err != nil {
			m.log(err.Error())
			return nil
		}
		cleanup := func() { os.RemoveAll(dir) }
		path := filepath.Join(dir, "install-ubuntu.sh")
		if err := os.WriteFile(path, []byte(source), 0600); err != nil {
			cleanup()
			m.log(err.Error())
			return nil
		}
		return m.openConsole(exec.CommandContext(m.ctx, "sh", path), "Ubuntu 初始化", cleanup)
	}
	for _, i := range m.pending {
		if catalog[i].pkg != "" {
			m.authorizing = true
			return tea.ExecProcess(exec.CommandContext(m.ctx, "sudo", "-v"), func(err error) tea.Msg { return authorizationDone{err} })
		}
	}
	return m.startTasks()
}

func (m *model) openConsole(cmd *exec.Cmd, title string, cleanup func()) tea.Cmd {
	c, err := startConsole(cmd, title, m.width, m.height, cleanup)
	if err != nil {
		m.log(err.Error())
		m.authorizing = false
		m.pending = nil
		return nil
	}
	m.busy = true
	c.showLog = !m.setup
	m.console = c
	return c.next()
}

func (m *model) prepare(all bool) {
	if m.busy || m.authorizing || (!m.setup && m.remaining > 0) {
		return
	}
	m.pending = nil
	if m.setup {
		m.pending = []int{-1}
		return
	}
	for i, row := range m.rows {
		if all && row.update && (len(m.selected) == 0 || m.selected[i]) || !all && i == m.order[m.cursor] && (row.update || row.status == "未安装") {
			m.pending = append(m.pending, i)
		}
	}
}

func (m *model) batch() tea.Cmd {
	m.prepare(true)
	if len(m.pending) == 0 {
		return nil
	}
	return m.confirm()
}

func (m *model) switchPage(setup bool) {
	if m.authorizing || m.busy {
		return
	}
	m.itemDetails = false
	m.setup = setup
	m.pending = nil
}

func (m *model) findSoftware(query string, from, direction int) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return false
	}
	count := len(m.order)
	for step := 1; step <= count; step++ {
		row := (from + direction*step + count) % count
		if strings.Contains(strings.ToLower(catalog[m.order[row]].name), query) {
			m.cursor = row
			return true
		}
	}
	return false
}

func (m *model) searchKey(msg tea.KeyMsg) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.searching = false
		m.cursor = m.searchStart
		return
	case tea.KeyEnter:
		m.searching = false
		if query := strings.TrimSpace(m.searchInput); query != "" {
			m.searchQuery = query
		}
		m.cursor = m.searchStart
		m.searchMiss = m.searchQuery != "" && !m.findSoftware(m.searchQuery, m.searchStart, 1)
		return
	case tea.KeyBackspace:
		_, size := utf8.DecodeLastRuneInString(m.searchInput)
		m.searchInput = m.searchInput[:len(m.searchInput)-size]
	case tea.KeySpace:
		m.searchInput += " "
	case tea.KeyRunes:
		for _, r := range msg.Runes {
			if unicode.IsPrint(r) {
				m.searchInput += string(r)
			}
		}
	default:
		return
	}
	m.cursor = m.searchStart
	m.findSoftware(m.searchInput, m.searchStart, 1)
}

func (m *model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case checked:
		m.rows[msg.index] = msg.result
		m.remaining--
		if m.remaining == 0 {
			m.forceRefresh = false
			for i := range m.selected {
				if !m.rows[i].update {
					delete(m.selected, i)
				}
			}
			m.log("检查完成")
		}
		return m, m.checkNext()
	case checkTick:
		m.frame++
		if m.remaining > 0 || (m.busy && m.console == nil) {
			return m, ticker()
		}
	case queuedEvent:
		m.queue[msg.index] = msg.status
		if msg.done && msg.status == "完成" {
			row := &m.rows[msg.index]
			row.current = msg.current
			row.update = false
			row.status = "已是最新"
		}
		if msg.done && msg.status == "失败" {
			m.failures[msg.index] = msg.log
		}
		if msg.log != "" {
			m.log(catalog[msg.index].name + " · " + msg.log)
		}
		return m, nextEvent(msg.events)
	case queueClosed:
		m.busy = false
		m.log("批量任务执行结束")
		return m, nil
	case consoleOutput:
		m.console.appendOutput(msg)
		return m, m.console.next()
	case consoleDone:
		m.console.tty = nil
		m.busy = false
		status := "完成"
		if msg.err != nil {
			status = "失败 · " + msg.err.Error()
			for i, step := range m.console.steps {
				switch step.status {
				case "执行中":
					m.console.steps[i].status = "已中止"
				case "待执行":
					m.console.steps[i].status = "未执行"
				}
			}
		}
		m.console.finished = status
		m.console.appendOutput([]byte("\n" + m.console.title + " · " + status + "\n"))
		m.log(m.console.title + " · " + status)
		return m, m.scan()
	case authorizationDone:
		m.authorizing = false
		if msg.err == nil {
			return m, m.startTasks()
		}
		m.pending = nil
		m.log("APT 授权 · " + msg.err.Error())
		return m, nil
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.console != nil && m.console.tty != nil {
			_ = pty.Setsize(m.console.tty, consoleSize(m.width, m.height))
		}
	case tea.MouseMsg:
		m.pendingG = false
		if m.searching {
			return m, nil
		}
		if m.console != nil {
			if msg.Button == tea.MouseButtonWheelUp {
				m.console.scrollBy(3)
			}
			if msg.Button == tea.MouseButtonWheelDown {
				m.console.scrollBy(-3)
			}
			return m, nil
		}
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			if len(m.pending) > 0 {
				if msg.Y == 3 && !m.authorizing {
					switch {
					case msg.X >= 1 && msg.X < 7:
						return m, m.confirm()
					case msg.X >= 8 && msg.X < 14:
						m.pending = nil
					}
				}
				return m, nil
			}
			if msg.Y == 0 {
				if msg.X >= 37 && msg.X < 45 {
					m.help = !m.help
				} else if msg.X >= 19 && msg.X < 37 {
					m.switchPage(true)
				} else if msg.X >= 7 && msg.X < 19 {
					m.switchPage(false)
				}
				return m, nil
			}
			if m.help || m.details || m.itemDetails {
				return m, nil
			}
			if m.setup && msg.Y == 6 {
				m.prepare(false)
				return m, nil
			}
			if !m.setup && msg.Y == 1 && !m.busy && m.remaining == 0 && !m.searching && !m.searchMiss {
				switch {
				case msg.X < recheckX:
					return m, m.batch()
				case msg.X < refreshX:
					return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
				case msg.X < searchX:
					return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}})
				}
				return m, nil
			}
			if !m.setup && msg.X > 0 && msg.X < m.listWidth()-1 && msg.Y >= 5 && msg.Y < 5+m.visibleRows() {
				row := m.offset + msg.Y - 5
				if row < len(m.rows) {
					m.cursor = row
					nameWidth, versionWidth := m.columnWidths()
					buttonStart := 1 + nameWidth + 2*versionWidth
					if msg.X >= buttonStart && msg.X < buttonStart+lipgloss.Width(updateButton) {
						m.prepare(false)
					}
				}
			}
		}
		if !m.setup && !m.help && !m.details && len(m.pending) == 0 {
			if msg.Button == tea.MouseButtonWheelUp {
				m.cursor--
			}
			if msg.Button == tea.MouseButtonWheelDown {
				m.cursor++
			}
		}

	case tea.KeyMsg:
		pendingG := m.pendingG
		m.pendingG = false
		if m.console != nil {
			if m.setup && msg.Type == tea.KeyF2 {
				m.console.showLog = !m.console.showLog
				m.console.showFailures = false
				m.console.scroll = 0
				return m, nil
			}
			if m.setup && m.console.tty == nil && msg.Type == tea.KeyF3 {
				if count, _ := m.console.failedSteps(); count > 0 {
					m.console.showFailures = !m.console.showFailures
					m.console.showLog = false
					m.console.scroll = 0
				}
				return m, nil
			}
			if m.console.tty == nil && (msg.Type == tea.KeyEsc || msg.Type == tea.KeyEnter) {
				m.console = nil
				return m, nil
			}
			m.console.key(msg, m.height)
			return m, nil
		}
		if m.searching {
			m.searchKey(msg)
			break
		}
		m.searchMiss = false
		key := msg.String()
		switch key {
		case "ctrl+c", "q":
			if !m.busy && !m.authorizing {
				return m, tea.Quit
			}
			return m, nil
		case "esc":
			if m.details {
				m.details = false
			} else if m.itemDetails {
				m.itemDetails = false
			} else if m.help {
				m.help = false
			} else if m.authorizing {
				return m, nil
			} else if len(m.pending) > 0 {
				m.pending = nil
			} else if m.setup {
				m.switchPage(false)
			}
			return m, nil
		case "f2":
			m.details = !m.details
			return m, nil
		case "?", "f1":
			m.help = !m.help
			return m, nil
		}
		if m.help || m.details || m.authorizing {
			return m, nil
		}
		if len(m.pending) > 0 {
			if key == "enter" {
				return m, m.confirm()
			}
			return m, nil
		}
		if m.itemDetails {
			if key == "r" && !m.busy && m.remaining == 0 {
				i := m.order[m.cursor]
				m.remaining = 1
				m.rows[i] = result{}
				ctx := context.WithValue(m.ctx, forceReleaseRefresh{}, true)
				return m, tea.Batch(ticker(), func() tea.Msg { return checked{i, check(ctx, catalog[i], m.home, m.ubuntu)} })
			}
			if key == "enter" && !m.busy && m.remaining == 0 {
				m.prepare(false)
				if len(m.pending) > 0 {
					m.itemDetails = false
					return m, m.confirm()
				}
			}
			return m, nil
		}
		switch key {
		case "1", "left", "h":
			m.switchPage(false)
		case "2", "right", "l":
			m.switchPage(true)
		case "/":
			if !m.setup {
				m.searching = true
				m.searchStart = m.cursor
				m.searchInput = ""
			}
		case "n", "N":
			if !m.setup && m.searchQuery != "" {
				direction := 1
				if key == "N" {
					direction = -1
				}
				m.searchMiss = !m.findSoftware(m.searchQuery, m.cursor, direction)
			}
		case "down", "j":
			if !m.setup {
				m.cursor++
			}
		case "up", "k":
			if !m.setup {
				m.cursor--
			}
		case "home":
			m.cursor = 0
		case "g", "gg":
			if !m.setup {
				if pendingG || key == "gg" {
					m.cursor = 0
				} else {
					m.pendingG = true
				}
			}
		case "end", "G":
			if key == "end" || !m.setup {
				m.cursor = len(m.rows) - 1
			}
		case "ctrl+d":
			if !m.setup {
				m.cursor += max(1, m.visibleRows()/2)
			}
		case "ctrl+u":
			if !m.setup {
				m.cursor -= max(1, m.visibleRows()/2)
			}
		case "pgdown":
			m.cursor += m.visibleRows()
		case "pgup":
			m.cursor -= m.visibleRows()
		case " ":
			i := m.order[m.cursor]
			if !m.setup && !m.busy && m.remaining == 0 && m.rows[i].update {
				if m.selected[i] {
					delete(m.selected, i)
				} else {
					m.selected[i] = true
				}
			}
		case "enter":
			if m.setup {
				m.prepare(false)
			} else {
				m.itemDetails = true
			}
		case "b":
			if !m.setup {
				return m, m.batch()
			}
		case "t":
			if !m.setup && !m.busy && m.remaining == 0 {
				for i := range catalog {
					if _, ok := m.failures[i]; ok && (m.rows[i].update || m.rows[i].status == "未安装") {
						m.pending = append(m.pending, i)
					}
				}
				if len(m.pending) > 0 {
					return m, m.confirm()
				}
			}
		case "r":
			if !m.setup && !m.busy && m.remaining == 0 {
				m.forceRefresh = true
				return m, m.scan()
			}
		case "R":
			if !m.setup && !m.busy && m.remaining == 0 {
				cmd := exec.CommandContext(m.ctx, "sudo", "apt-get", "-o", "APT::Update::Error-Mode=any", "update")
				return m, m.openConsole(cmd, "刷新 APT 索引", func() {})
			}
		}
	}
	m.cursor = min(len(catalog)-1, max(0, m.cursor))
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+m.visibleRows() {
		m.offset = m.cursor - m.visibleRows() + 1
	}
	return m, nil
}

var ocean = lipgloss.NewStyle().Foreground(lipgloss.Color("#83D8ED"))
var muted = lipgloss.NewStyle().Foreground(lipgloss.Color("#9BADC6"))
var disabledShortcut = lipgloss.NewStyle().Foreground(lipgloss.Color("#727780"))
var selectedRow = lipgloss.NewStyle().Background(lipgloss.Color("#203956")).Foreground(lipgloss.Color("#D7E3F4"))
var availableUpdate = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFD166")).Bold(true)

func (m *model) visibleRows() int { return max(1, m.height-6) }
func (m *model) listWidth() int {
	return m.width
}

const (
	updateButton = "[更新]"
	recheckX     = 14
	refreshX     = recheckX + 12
	searchX      = refreshX + 17
)

func (m *model) columnWidths() (int, int) {
	width := m.listWidth()
	nameWidth := min(25, max(13, (width-2)/3))
	versionWidth := max(8, (width-nameWidth-4)/3)
	return nameWidth, versionWidth
}

func panel(width int, title string, lines []string) string {
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#426286")).Width(max(1, width-2)).Render(ocean.Render(title) + "\n" + strings.Join(lines, "\n"))
}
func column(value string, width int) string {
	value = ansi.Truncate(value, width, "…")
	return value + strings.Repeat(" ", max(0, width-lipgloss.Width(value)))
}

func shortcutBar(width int, text string) string {
	for ansi.StringWidth(text) > width {
		i := strings.LastIndex(text, "  ")
		if i < 0 {
			break
		}
		text = text[:i]
	}
	return ansi.Truncate(text, width, "…")
}

func (m *model) View() string {
	if m.console != nil {
		c := m.console
		shortcuts := "Enter 提交  Ctrl+C 中断"
		if c.tty == nil {
			shortcuts = "Enter / Esc 返回"
		}
		width, height := max(1, m.width-2), max(1, m.height-5)
		title := "详细日志"
		lines := c.visible(width, height)
		if m.setup && c.showFailures {
			title = "失败项目"
			details := *c
			details.lines = c.failureLines()
			details.partial = nil
			lines = details.visible(width, height)
			shortcuts += "  F2 日志  F3 步骤"
		} else if m.setup && !c.showLog {
			title = "初始化进度"
			lines = c.progress(width, height)
			shortcuts += "  F2 日志"
		} else if m.setup {
			shortcuts += "  F2 步骤"
		}
		if m.setup && c.tty == nil && !c.showFailures {
			if count, _ := c.failedSteps(); count > 0 {
				shortcuts += "  F3 失败"
			}
		}
		shortcuts += "  PgUp/PgDn 滚动  滚轮"
		for len(lines) < height {
			lines = append(lines, "")
		}
		return ocean.Render(ansi.Truncate("envkit  /  "+c.title, m.width, "…")) + "\n" +
			muted.Render(shortcutBar(m.width, shortcuts)) + "\n" + panel(m.width, title, lines)
	}
	if m.width < 42 || m.height < 13 {
		return "EnvKit · 请放大终端（至少 42 × 13）"
	}
	tabs := []string{"1 软件管理", "2 Ubuntu 初始化"}
	active := 0
	if m.setup {
		active = 1
	}
	tabs[active] = ocean.Render(tabs[active])
	header := "envkit  " + strings.Join(tabs, "  ")
	if m.width < 45 {
		header += muted.Render("  ?")
	} else {
		header += muted.Render("  ? 帮助")
	}
	if ubuntu := "  Ubuntu " + m.ubuntu; lipgloss.Width(header+ubuntu) <= m.width {
		header += muted.Render(ubuntu)
	}
	label := fmt.Sprintf("b 更新全部 %d", m.countUpdates())
	if len(m.selected) > 0 {
		label = fmt.Sprintf("b 更新所选 %d", len(m.selected))
	}
	action := muted
	if m.busy || m.remaining > 0 {
		action = disabledShortcut
	}
	shortcuts := column(action.Render(label), recheckX) +
		column(action.Render("r 重查状态"), refreshX-recheckX) +
		column(action.Render("R 刷新 APT 索引"), searchX-refreshX) +
		muted.Render("/ 搜索  F2 日志") + "  " + action.Render("空格勾选") + "  " + muted.Render("Enter 详情")
	if len(m.failures) > 0 {
		shortcuts += "  " + action.Render("t 重试失败项")
	}
	if m.searchQuery != "" {
		shortcuts += "  " + muted.Render("n/N 下个/上个")
	}
	quit := muted
	if m.busy || m.authorizing {
		quit = disabledShortcut
	}
	shortcuts += "  " + quit.Render("q 退出") + "  " + muted.Render("↑↓ 浏览")
	if m.searching {
		hint := "  Enter 搜索  Esc/Ctrl+C 取消"
		shortcuts = "/" + ansi.TruncateLeft(m.searchInput, max(0, ansi.StringWidth(m.searchInput)+ansi.StringWidth(hint)-m.width+3), "…") + "▏" + hint
	} else if m.searchMiss {
		shortcuts = "未找到软件：" + ansi.Truncate(m.searchQuery, m.width-24, "…") + "  / 重新搜索"
	}
	if m.searching || m.searchMiss {
		shortcuts = muted.Render(ansi.Truncate(shortcuts, m.width, "…"))
	} else {
		shortcuts = shortcutBar(m.width, shortcuts)
	}
	switch {
	case m.details:
		logs := m.logs[max(0, len(m.logs)-m.visibleRows()):]
		lines := make([]string, len(logs))
		for i, line := range logs {
			lines[i] = ansi.Truncate(line, m.width-2, "…")
		}
		return header + "\n" + panel(m.width, "执行日志 · F2 / Esc 返回", lines)
	case m.itemDetails:
		i := m.order[m.cursor]
		row := m.rows[i]
		lines := []string{"当前  " + row.current, "可用  " + row.next, row.status}
		if !row.asset.CachedAt.IsZero() {
			lines = append(lines, "GitHub 缓存时间  "+row.asset.CachedAt.Local().Format("2006-01-02 15:04:05"))
		}
		if state := m.queue[i]; state != "" {
			lines = append(lines, m.taskStatus(state))
		}
		if reason := m.failures[i]; reason != "" {
			lines = append(lines, reason)
		}
		action := "Esc 返回"
		if !m.busy && m.remaining == 0 {
			action = "r 重查此项    " + action
			if row.update || row.status == "未安装" {
				action = "Enter " + map[bool]string{true: "更新", false: "安装"}[row.update] + "    " + action
			}
		}
		return header + "\n" + panel(m.width, catalog[i].name, append(lines, action))
	case m.help:
		return header + "\n" + panel(m.width, "快捷键", []string{
			"1/2 或 ←/→ 或 h/l  软件管理/初始化",
			"↑↓ 或 k/j 移动  PgUp/PgDn 翻页",
			"gg/G 或 Home/End 首尾  Ctrl+U/D 半页",
			"/ 搜索  n/N 下个/上个  Esc 取消",
			"空格 勾选  b 批量更新  t 重试失败项",
			"r 重查状态  R 刷新 APT 索引",
			"Enter 详情/确认  Esc 返回",
			"? 或 F1 帮助  F2 日志  q/Ctrl+C 退出",
			"初始化  F2 步骤/日志  F3 失败项目",
		})
	case len(m.pending) > 0:
		lines := []string{"[确认] [返回]  Enter / Esc"}
		if m.setup {
			lines = append(lines, "执行 Ubuntu 初始化。进度和交互提示会显示在此界面。")
		} else {
			limit := max(1, m.height-7)
			for n, i := range m.pending {
				if n >= limit {
					lines = append(lines, fmt.Sprintf("另有 %d 项", len(m.pending)-n))
					break
				}
				line := catalog[i].name + "  " + m.rows[i].current + " → " + m.rows[i].next
				if catalog[i].binary == "starship" && starshipConfigStatus(m.home) == starshipOverwriteStatus {
					line += "（覆盖自定义 starship.toml，原配置备份为 .bak）"
				}
				lines = append(lines, line)
			}
		}
		return header + "\n" + panel(m.width, "确认操作", lines)
	case m.setup:
		lines := []string{"阶段一  软件源、系统维护和代理工具", "阶段二  本地代理验证、开发环境与桌面配置", "", "Enter  启动初始化   Esc  返回"}
		if m.busy {
			lines = append(lines, "等待当前任务完成")
		}
		return header + "\n" + panel(m.width, "Ubuntu 初始化", lines)
	}
	title := fmt.Sprintf("并行检查 %d/%d", len(catalog)-m.remaining, len(catalog))
	if m.busy {
		title = fmt.Sprintf("%s 更新中 · 已用 %s", m.spinner(), time.Since(m.taskStarted).Truncate(time.Second))
	} else if m.remaining == 0 {
		title = fmt.Sprintf("软件清单 · %d 项可更新", m.countUpdates())
	}
	if len(m.queue) > 0 {
		done := 0
		for _, state := range m.queue {
			if state == "完成" {
				done++
			}
		}
		title += fmt.Sprintf(" · 本次 %d 项 · 完成 %d · 失败 %d", len(m.queue), done, len(m.failures))
	}
	listWidth := m.listWidth()
	nameWidth, versionWidth := m.columnWidths()
	versionsHeader := column("当前", versionWidth) + column("可用", versionWidth)
	if listWidth < 65 {
		versionsHeader = column("当前 → 可用", 2*versionWidth)
	}
	lines := []string{muted.Render(column("软件", nameWidth) + versionsHeader + "状态")}
	count := m.visibleRows()
	for pos := m.offset; pos < min(m.offset+count, len(catalog)); pos++ {
		i := m.order[pos]
		row := m.rows[i]
		state := row.status
		if taskState, ok := m.queue[i]; ok && m.busy {
			state = m.taskStatus(taskState)
		}
		if state == "" {
			state = m.spinner() + " 检查中"
		}
		if m.remaining == 0 && !m.busy {
			if row.update {
				state = updateButton
			}
			if taskState := m.queue[i]; taskState == "失败" || (taskState == "完成" && row.status == "已是最新") {
				state = taskState
				if row.update {
					state = updateButton + " " + taskState
				}
			}
		}
		name := catalog[i].name
		if m.selected[i] {
			name = "✓ " + name
		}
		versionCells := column(row.current, versionWidth) + column(row.next, versionWidth)
		if listWidth < 65 {
			v := row.current
			if row.next != "" && row.next != row.current {
				v += " → " + row.next
			}
			versionCells = column(v, 2*versionWidth)
		}
		nameCell := column(name, nameWidth)
		stateCell := ansi.Truncate(state, max(1, listWidth-2-nameWidth-versionWidth*2), "…")
		if row.update && !m.busy && m.queue[i] != "失败" {
			highlight := availableUpdate
			if pos == m.cursor {
				highlight = highlight.Inherit(selectedRow)
				versionCells = selectedRow.Render(versionCells)
			}
			nameCell = highlight.Render(nameCell)
			stateCell = highlight.Render(stateCell)
		}
		line := nameCell + versionCells + stateCell
		if pos == m.cursor {
			line = selectedRow.Width(listWidth - 2).Render(line)
		} else if m.queue[i] == "失败" {
			line = lipgloss.NewStyle().Foreground(lipgloss.Color("203")).Render(line)
		} else if row.status == "已是最新" {
			line = muted.Render(line)
		}
		lines = append(lines, line)
	}
	return header + "\n" + shortcuts + "\n" + panel(listWidth, title, lines)
}

func (m *model) countUpdates() int {
	count := 0
	for _, row := range m.rows {
		if row.update {
			count++
		}
	}
	return count
}
