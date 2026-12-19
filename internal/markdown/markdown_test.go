package markdown_test

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/templates"
)

func TestEscape(t *testing.T) {
	t.Parallel()
	got := markdown.Escape(`a <b> & *c* _d_ [e](f) |g| \h` + "`i`")
	want := `a &lt;b&gt; &amp; &#42;c&#42; &#95;d&#95; &#91;e&#93;(f) &#124;g&#124; &#92;h&#96;i&#96;`
	if got != want {
		t.Errorf("Escape = %q, want %q", got, want)
	}
}

func TestGitHubURL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		segments []string
		want     string
	}{
		{[]string{"octocat"}, "https://github.com/octocat"},
		{[]string{"acme/rocket", "commits"}, "https://github.com/acme/rocket/commits"},
		{[]string{"a b/c?d"}, "https://github.com/a%20b/c%3Fd"},
		{[]string{"/lead/", ""}, "https://github.com/lead"},
	} {
		if got := markdown.GitHubURL(tc.segments...); got != tc.want {
			t.Errorf("GitHubURL(%q) = %q, want %q", tc.segments, got, tc.want)
		}
	}
}

func TestWithQuery(t *testing.T) {
	t.Parallel()
	if got := markdown.WithQuery("https://x", nil); got != "https://x" {
		t.Errorf("WithQuery(nil) = %q", got)
	}
	got := markdown.WithQuery("https://x", url.Values{"q": {"is:pr author:me"}})
	if want := "https://x?q=is%3Apr+author%3Ame"; got != want {
		t.Errorf("WithQuery = %q, want %q", got, want)
	}
}

func TestLinkAndImage(t *testing.T) {
	t.Parallel()
	if got, want := markdown.Link(`https://x?a=1&b="2"`, "<b>t</b>"), `<a href="https://x?a=1&amp;b=&#34;2&#34;"><b>t</b></a>`; got != want {
		t.Errorf("Link = %q, want %q", got, want)
	}
	if got := markdown.Image("", "alt", 16); got != "" {
		t.Errorf("Image with no src = %q, want empty", got)
	}
	if got, want := markdown.Image("https://a/b", `"x"`, 16), `<img src="https://a/b" alt="&#34;x&#34;" width="16" height="16">`; got != want {
		t.Errorf("Image = %q, want %q", got, want)
	}
}

var assembleSections = []markdown.Section{
	{Slug: "notable", Body: "N"},
	{Slug: "languages", Body: "L"},
}

func TestAssemble_DefaultDocument(t *testing.T) {
	t.Parallel()
	got := markdown.Assemble(assembleSections, "")
	want := "<!-- github-metrics:notable:start -->\nN\n<!-- github-metrics:notable:end -->\n\n" +
		"<!-- github-metrics:languages:start -->\nL\n<!-- github-metrics:languages:end -->\n"
	if got != want {
		t.Errorf("Assemble =\n%q\nwant\n%q", got, want)
	}
}

func TestAssemble_Template(t *testing.T) {
	t.Parallel()
	tmpl := "# Me\n\n<!-- github-metrics:notable -->\n\nText\n\n" +
		"<!-- github-metrics:languages:start -->\nstale\n<!-- github-metrics:languages:end -->\n\n" +
		"<!-- github-metrics:stars -->\n"
	got := markdown.Assemble(assembleSections, tmpl)
	want := "# Me\n\n<!-- github-metrics:notable:start -->\nN\n<!-- github-metrics:notable:end -->\n\nText\n\n" +
		"<!-- github-metrics:languages:start -->\nL\n<!-- github-metrics:languages:end -->\n\n" +
		"<!-- github-metrics:stars:start -->\n<!-- github-metrics:stars:end -->\n"
	if got != want {
		t.Errorf("Assemble =\n%q\nwant\n%q", got, want)
	}
	// The output is a template of the next run, giving the same result.
	if again := markdown.Assemble(assembleSections, got); again != got {
		t.Errorf("Assemble is not idempotent:\n%q\nthen\n%q", got, again)
	}
}

func TestAssemble_AllMarker(t *testing.T) {
	t.Parallel()
	got := markdown.Assemble(assembleSections, "Intro\n<!-- github-metrics:all -->\n")
	want := "Intro\n<!-- github-metrics:all:start -->\n" +
		"<!-- github-metrics:notable:start -->\nN\n<!-- github-metrics:notable:end -->\n\n" +
		"<!-- github-metrics:languages:start -->\nL\n<!-- github-metrics:languages:end -->\n" +
		"<!-- github-metrics:all:end -->\n"
	if got != want {
		t.Errorf("Assemble =\n%q\nwant\n%q", got, want)
	}
	if again := markdown.Assemble(assembleSections, got); again != got {
		t.Errorf("Assemble is not idempotent:\n%q\nthen\n%q", got, again)
	}
}

func TestRender(t *testing.T) {
	t.Parallel()
	markdown.Register("test-md", func(context.Context, *templates.PartialContext) (string, error) {
		return "from markdown", nil
	})
	markdown.Register("test-empty", func(context.Context, *templates.PartialContext) (string, error) {
		return "", nil
	})
	enabled := func(slug string) bool { return slug != "test-off" }
	svgPath := func(slug string) (string, bool) { return "renders/" + slug + ".svg", slug == "test-svg" }

	sections, omitted, err := markdown.Render(context.Background(), &templates.PartialContext{Now: time.Now},
		[]string{"test-md", "test-off", "test-svg", "test-nosvg", "test-empty"}, enabled, svgPath)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	want := []markdown.Section{
		{Slug: "test-md", Body: "from markdown"},
		{Slug: "test-svg", Body: `<img src="renders/test-svg.svg" alt="test-svg" width="480">`},
	}
	if len(sections) != len(want) {
		t.Fatalf("sections = %+v, want %+v", sections, want)
	}
	for i := range want {
		if sections[i] != want[i] {
			t.Errorf("sections[%d] = %+v, want %+v", i, sections[i], want[i])
		}
	}
	if len(omitted) != 1 || omitted[0] != "test-nosvg" {
		t.Errorf("omitted = %v, want [test-nosvg]", omitted)
	}
}

func TestRender_PartialError(t *testing.T) {
	t.Parallel()
	markdown.Register("test-err", func(context.Context, *templates.PartialContext) (string, error) {
		return "", errors.New("boom")
	})
	_, _, err := markdown.Render(context.Background(), &templates.PartialContext{Now: time.Now},
		[]string{"test-err"}, func(string) bool { return true }, nil)
	if err == nil {
		t.Fatal("Render: want error")
	}
}
