//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jtrull101/tcpview/internal/testsupport/chaos"
)

const guideValidator = "scripts/check-guide.awk"

// TestWorkspaceGuide verifies that previews and CI both use the locked, checked build.
func TestWorkspaceGuide(t *testing.T) {
	t.Parallel()
	const build = "uv run --isolated --locked zensical build --strict"
	const sources = "find docs -type f -name '*.md'"
	const check = "awk -f " + guideValidator
	const preview = "uv run --isolated --locked zensical serve"
	for _, target := range []string{"docs", "docs-serve"} {
		t.Run(target, func(t *testing.T) {
			t.Parallel()
			out, err := exec.CommandContext(t.Context(), "make", "-n", target).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			steps := []string{build, sources, check}
			if target == "docs-serve" {
				steps = append(steps, preview)
			}
			remaining := string(out)
			for _, step := range steps {
				_, rest, found := strings.Cut(remaining, step)
				if !found {
					t.Fatalf("missing guide step %q in %s", step, out)
				}
				remaining = rest
			}
		})
	}
}

// guidePage renders the link shapes emitted by the pinned classic theme.
func guidePage(targets ...string) string {
	var html strings.Builder
	for _, link := range targets {
		fmt.Fprintf(&html, "<a href=\"%s\" class=\"md-nav__link\">page</a>\n", link)
	}
	return html.String()
}

// writeGuidePage replaces one page of a test-local generated site.
func writeGuidePage(t *testing.T, dir, page, html string) {
	t.Helper()
	path := filepath.Join(dir, "site", page, "index.html")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(html), 0600); err != nil {
		t.Fatal(err)
	}
}

// checkGuide verifies status and the specific diagnostic for each injected fault.
func checkGuide(t *testing.T, dir, pages, want string) {
	t.Helper()
	script, err := filepath.Abs(guideValidator)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "awk", "-f", script)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(pages)
	out, err := cmd.CombinedOutput()
	if want == "" {
		if err != nil || len(out) != 0 {
			t.Fatalf("valid guide rejected: %v %s", err, out)
		}
	} else if err == nil || !strings.Contains(string(out), want) {
		t.Fatalf("missed guide fault %q: %v %s", want, err, out)
	}
}

// TestGuideNavigation verifies link resolution and recovery after each layout fault.
func TestGuideNavigation(t *testing.T) {
	t.Parallel()
	const pages = "docs/index.md\ndocs/topic/index.md\ndocs/topic/usage.md\n"
	const article = `<p><a href="../?query#anchor">up</a><a href="/topic/usage/">self</a><a href="../../image.png">image</a></p>
<a href="https://example.org">external</a><a href="//example.org">relative</a><a href="#local">local</a>`
	normal := guidePage("../..", "..", "././", "#section") + article
	for _, tc := range []struct {
		name, sources, content, want string
	}{
		{"omitted", pages, guidePage("../..", "."), "0 links"},
		{"duplicate", pages, normal + guidePage("../usage/"), "2 links"},
		{"missing target", pages, normal + guidePage("../absent.md"), "absent.md"},
		{"unresolved page", pages, normal + `<a href="./">ok</a><a href="missing">bad</a>`, "unresolved page missing"},
		{"escape root", pages, normal + `<a href="../../../topic/">escape</a>`, "unresolved page ../../../topic/"},
		{"collision", pages + "docs/topic.md\n", normal, "2 source pages"},
		{"no home", "docs/topic.md\n", normal, "docs/index.md"},
		{"unbuilt", pages + "docs/missing.md\n", normal, "site/missing/index.html"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			writeGuidePage(t, dir, "", guidePage("", "./topic/", "./topic/usage/"))
			writeGuidePage(t, dir, "topic", guidePage("..", "./", "usage/"))
			const page = "topic/usage"
			run := chaos.Builder{
				Name: tc.name,
				Faults: []chaos.Fault{{
					Inject:    func() { writeGuidePage(t, dir, page, tc.content) },
					Remediate: func() { writeGuidePage(t, dir, page, normal) },
				}},
				During: []func(*testing.T){func(t *testing.T) { checkGuide(t, dir, tc.sources, tc.want) }},
				After:  []func(*testing.T){func(t *testing.T) { checkGuide(t, dir, pages, "") }},
			}.Build()
			run(t)
		})
	}
}

// TestGuideLoad validates a full navigation tree on every generated page.
func TestGuideLoad(t *testing.T) {
	t.Parallel()
	const count = 128
	const deadline = 10 * time.Second
	dir := t.TempDir()
	var sources strings.Builder
	sources.WriteString("docs/index.md\n")
	links := []string{"/"}
	for i := 1; i < count; i++ {
		fmt.Fprintf(&sources, "docs/page%d.md\n", i)
		links = append(links, fmt.Sprintf("/page%d/", i))
	}
	html := guidePage(links...)
	for _, link := range links {
		writeGuidePage(t, dir, link, html)
	}
	start := time.Now()
	checkGuide(t, dir, sources.String(), "")
	if elapsed := time.Since(start); elapsed > deadline {
		t.Fatalf("%d guide links took %s, budget %s", count*count, elapsed, deadline)
	}
}
