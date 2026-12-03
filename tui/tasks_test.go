package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackageDownloadsRunConcurrentlyAndInstallAsReady(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("ENVKIT_TEST_DIR", dir)
	commands := map[string]string{
		"apt-get": `#!/bin/sh
set -eu
test "$1" = download
package=${2%%=*}
if [ "$package" = broken ]; then exit 1; fi
touch "$ENVKIT_TEST_DIR/$package.ready"
while [ ! -f "$ENVKIT_TEST_DIR/alpha.ready" ] || [ ! -f "$ENVKIT_TEST_DIR/beta.ready" ]; do
	sleep 0.01
done
if [ "$package" = beta ]; then
 while [ ! -f "$ENVKIT_TEST_DIR/transactions" ]; do sleep 0.01; done
fi
touch "$package.deb"
`,
		"dpkg-query": "#!/bin/sh\nprintf 'installed\\t2'\n",
		"sudo": `#!/bin/sh
printf '%s\n' "$*" >> "$ENVKIT_TEST_DIR/transactions"
`,
	}
	for name, script := range commands {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	plan := []taskPlan{
		{index: 0, item: entry{pkg: "alpha"}, state: result{next: "2"}},
		{index: 1, item: entry{pkg: "beta"}, state: result{next: "2"}},
		{index: 2, item: entry{pkg: "broken"}, state: result{next: "2"}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	events := make(chan taskEvent, 32)
	go executeTasks(ctx, plan, dir, events)
	finished := map[int]string{}
	for event := range events {
		if event.done {
			finished[event.index] = event.status
		}
	}
	if finished[0] != "完成" || finished[1] != "完成" || finished[2] != "失败" {
		t.Fatalf("unexpected task results: %v", finished)
	}
	data, err := os.ReadFile(filepath.Join(dir, "transactions"))
	if err != nil {
		t.Fatal(err)
	}
	tx := string(data)
	if strings.Count(tx, "\n") != 2 || !strings.Contains(strings.Split(tx, "\n")[0], "/alpha.deb") || !strings.Contains(tx, "/beta.deb") {
		t.Fatalf("expected sequential transactions starting with alpha: %s", tx)
	}
}
