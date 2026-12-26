package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the HTML returned by the plugin, not a separate copy of its script.
func TestPageJavaScript(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js 18+ is required for the frontend regression suite")
	}
	page := filepath.Join(t.TempDir(), "usage.html")
	if err := os.WriteFile(page, []byte(usagePageHTML()), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "tests/page.test.cjs")
	cmd.Env = append(os.Environ(), "USAGE_STATS_TEST_PAGE="+page)
	output, err := cmd.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("frontend regression suite: %v", err)
	}
}
