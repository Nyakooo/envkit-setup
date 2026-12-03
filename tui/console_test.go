package main

import (
	"os/exec"
	"strings"
	"testing"
	"time"

	envkit "github.com/Nyakooo/envkit-setup"
	tea "github.com/charmbracelet/bubbletea"
)

func TestInitializerPreservesStandaloneScript(t *testing.T) {
	source, err := initializerSource(envkit.Installer)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(source, "PYKEYDIDS") {
		t.Fatal("embedded initializer must preserve keyboard source selection")
	}
	check := exec.Command("sh", "-n")
	check.Stdin = strings.NewReader(source)
	if out, err := check.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if strings.Contains(source, "\n  enter_configured_zsh\n}") {
		t.Fatal("initializer would hand off to an interactive shell")
	}
}

func TestConsoleStreamsPromptsAndKeepsPasswordsHidden(t *testing.T) {
	command := exec.Command("sh", "-c", `
   stty -echo
   printf 'Password: ' > /dev/tty
   IFS= read -r supplied
   stty echo
   test "$supplied" = 'local-test-secret' || exit 2
   printf '\nAccepted\n'
 `)
	c, err := startConsole(command, "Test", 80, 24, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer c.tty.Close()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	sent := false
	for {
		select {
		case event := <-c.events:
			switch msg := event.(type) {
			case consoleOutput:
				c.appendOutput(msg)
				if !sent && strings.Contains(string(c.partial), "Password: ") {
					sent = true
					c.send("local-test-secret\r")
				}
			case consoleDone:
				if msg.err != nil {
					t.Fatal(msg.err)
				}
				output := strings.Join(c.visible(78, 15), "\n")
				if !sent || !strings.Contains(output, "Accepted") || strings.Contains(output, "local-test-secret") {
					t.Fatalf("unexpected output: %q", output)
				}
				return
			}
		case <-timer.C:
			t.Fatal("console did not finish")
		}
	}
}

func TestInitializerViewShowsStepsAndKeepsLogsAvailable(t *testing.T) {
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.setup = true
	m.console = &console{title: "Ubuntu 初始化"}
	m.console.appendOutput([]byte("\x1eenvkit-step:pending\tTermune\r\n\x1eenvkit-step:pending\t代理配置\r\n\x1eenvkit-step:pending\tDocker\r\n"))
	m.console.appendOutput([]byte("\x1eenvkit-step:running\tTermune\r\napt command output\r\n\x1eenvkit-step:skip\tTermune\r\n"))
	m.console.appendOutput([]byte("\x1eenvkit-step:running\t代理配置\r\n请输入代理端口："))
	view := m.View()
	for _, expected := range []string{"Termune", "跳过", "代理配置", "执行中", "请输入代理端口", "Docker", "待执行"} {
		if !strings.Contains(view, expected) {
			t.Fatalf("missing %q from initialization view: %s", expected, view)
		}
	}
	if strings.Contains(view, "apt command output") {
		t.Fatal("command output is visible by default")
	}
	m.console.showLog = true
	if !strings.Contains(m.View(), "apt command output") {
		t.Fatal("command output is missing from the log view")
	}
}

func TestInitializationPlanSurvivesProxyFailure(t *testing.T) {
	source := strings.SplitN(envkit.Installer, "\n# Single execution entry point.", 2)[0]
	command := exec.Command("sh")
	command.Stdin = strings.NewReader(source + `
TMP=$(mktemp -d)
STATE="$TMP/state"
mkdir "$STATE"
touch "$STATE/proxy-tool"
ENVKIT_STEP_PROGRESS=1
preflight() { DE=other; }
user_dirs_setup() { record_step_event skip; }
curl() {
  case "$*" in
    *https://github.com/*) return 7 ;;
    *) return 99 ;;
  esac
}
# Supply input without consuming commands from the script's stdin.
main <<'INPUT'
7890
INPUT
`)
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatal("initialization should stop after the proxy connection fails")
	}
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.setup = true
	m.console = &console{title: "Ubuntu 初始化"}
	m.console.appendOutput(output)
	m.Update(consoleDone{err: err})
	if len(m.console.steps) < 30 {
		t.Fatalf("missing initialization plan: %v", m.console.steps)
	}
	for _, want := range []string{"本地代理验证", "失败", "APT 索引", "未执行", "7890", "curl 7"} {
		if !strings.Contains(m.View(), want) {
			t.Fatalf("initialization view is missing %q:\n%s", want, m.View())
		}
	}
}

func TestInitializerViewportStaysFullDuringOutput(t *testing.T) {
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.width, m.height = 48, 18
	m.setup = true
	m.console = &console{title: "Ubuntu 初始化"}
	m.console.recordStep("pending", "APT 索引")
	m.console.recordStep("pending", "Docker")
	m.console.recordStep("running", "APT 索引")

	before := strings.Split(m.View(), "\n")
	for _, chunk := range []string{"7% [下载中]\r", "获取软件包\n", "12% [执行中]", "\r\n请输入代理端口："} {
		m.console.appendOutput([]byte(chunk))
		after := strings.Split(m.View(), "\n")
		if len(after) != m.height {
			t.Fatalf("view has %d rows, want %d", len(after), m.height)
		}
		for i := 0; i < 5; i++ {
			if after[i] != before[i] {
				t.Fatalf("list changed at row %d during output: %q", i, after[i])
			}
		}
		if strings.Contains(m.View(), "12% [执行中]") && !strings.Contains(m.View(), "请输入代理端口") {
			t.Fatal("download output appeared in the status area")
		}
	}
	m.console.appendOutput([]byte("7890"))
	if !strings.Contains(m.View(), "请输入代理端口：7890") {
		t.Fatal("interactive prompt and typed input are missing")
	}
}

func TestInitializationPreservesOptionalFailures(t *testing.T) {
	m := newModel(t.Context(), t.TempDir(), "26.04")
	m.setup = true
	m.console = &console{title: "Ubuntu 初始化"}
	m.console.appendOutput([]byte(
		"\x1eenvkit-step:pending\tZed\n\x1eenvkit-step:pending\tLocalSend\n\x1eenvkit-step:pending\tDocker\n" +
			"\x1eenvkit-step:running\tZed\n\x1eenvkit-step:error\t版本信息下载失败\n\x1eenvkit-step:failure\tZed\n" +
			"\x1eenvkit-step:running\tLocalSend\ncurl: (22) The requested URL returned error: 403\n\x1eenvkit-step:failure\tLocalSend\n" +
			"\x1eenvkit-step:running\tDocker\n\x1eenvkit-step:success\tDocker\n",
	))
	m.console.finished = "失败 · exit status 1"
	if !strings.Contains(m.View(), "2 项失败") {
		t.Fatal("missing failure count after a later successful step")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyF3})
	for _, expected := range []string{"Zed", "版本信息下载失败", "LocalSend", "error: 403"} {
		if !strings.Contains(m.View(), expected) {
			t.Fatalf("missing %q from failure view: %s", expected, m.View())
		}
	}
}
