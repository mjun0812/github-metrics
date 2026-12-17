package sourcecode

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/boyter/scc/v3/processor"
)

// Lines totals the lines of a set of files as scc classifies them.
type Lines struct {
	Files   int64 `json:"files"`
	Code    int64 `json:"code"`
	Comment int64 `json:"comment"`
	Blank   int64 `json:"blank"`
	Bytes   int64 `json:"bytes"`
}

// Add adds other to lines.
func (lines *Lines) Add(other Lines) {
	lines.Files += other.Files
	lines.Code += other.Code
	lines.Comment += other.Comment
	lines.Blank += other.Blank
	lines.Bytes += other.Bytes
}

// Counts is the line count of a tree, by linguist language.
type Counts struct {
	Languages map[string]Lines `json:"languages"`
	// Skipped totals the files left out: vendored, documentation,
	// generated, binary and unrecognized files, and those of a category
	// the caller did not ask for.
	Skipped Lines `json:"skipped"`
}

// Total sums the counted languages.
func (counts Counts) Total() Lines {
	var total Lines
	for _, lines := range counts.Languages {
		total.Add(lines)
	}
	return total
}

var sccSetup sync.Once

// setupSCC loads scc's language database once. scc keeps it in
// package variables, which every later count reads.
func setupSCC() {
	sccSetup.Do(processor.ProcessConstants)
}

// CountFile counts the lines of the file at filePath holding content
// with scc. The file is named by its linguist language, which go-enry
// detects as the languages plugin does; scc's language for the file
// decides which lines are comments. A file scc does not know has its
// non-blank lines counted as code. ok is false, and the file is not
// counted, when it is binary, vendored, documentation, generated or of
// no linguist language.
func CountFile(filePath string, content []byte) (lang string, lines Lines, ok bool) {
	text := string(content)
	if IsBinary(text) {
		return "", Lines{}, false
	}
	lang = DetectLanguage(filePath, text)
	if lang == "" {
		return "", Lines{}, false
	}
	setupSCC()
	job := newJob(filePath, content)
	if sccLang := sccLanguage(job.Filename, content); sccLang != "" {
		job.Language = sccLang
		processor.CountStats(job)
	} else {
		countPlain(job)
	}
	return lang, Lines{
		Files:   1,
		Code:    job.Code,
		Comment: job.Comment,
		Blank:   job.Blank,
		Bytes:   job.Bytes,
	}, true
}

// newJob returns scc's job for the file at filePath holding content.
func newJob(filePath string, content []byte) *processor.FileJob {
	return &processor.FileJob{
		Filename: path.Base(filePath),
		Location: filePath,
		Content:  content,
		Bytes:    int64(len(content)),
	}
}

// sccLanguage returns scc's language for a file named name holding
// content, as scc's own walk picks it, or "" when scc knows none.
func sccLanguage(name string, content []byte) string {
	possible, _ := processor.DetectLanguage(name)
	lang := processor.DetermineLanguage(name, "", possible, content)
	if lang != processor.SheBang {
		return lang
	}
	lang, err := processor.DetectSheBang(string(content[:min(len(content), shebangSniffSize)]))
	if err != nil {
		return ""
	}
	return lang
}

// shebangSniffSize is how much of a file scc reads for its #! line.
const shebangSniffSize = 200

// countPlain counts a file of a language scc does not know: blank
// lines are blank and every other line is code.
func countPlain(job *processor.FileJob) {
	if len(job.Content) == 0 {
		return
	}
	for line := range bytes.SplitSeq(job.Content, []byte("\n")) {
		switch {
		case len(bytes.TrimSpace(line)) == 0:
			job.Blank++
		default:
			job.Code++
		}
	}
	// A final newline ends the last line rather than starting another.
	if bytes.HasSuffix(job.Content, []byte("\n")) {
		job.Blank--
	}
}

// MaxCountedSize is the size above which a file is skipped without
// being read: a source file that large is nearly always generated or
// data, and counting it would hold all of it in memory.
const MaxCountedSize = 8 << 20

// CountTree counts the lines of every file in the tree of the head
// commit of the git repository at dir, by CountFile, keeping only the
// languages include accepts; a nil include keeps every language.
// Vendored and documentation paths and files over MaxCountedSize are
// skipped unread, and a binary file after its first BinarySniffSize
// bytes. Submodules and symbolic links are not followed. It stops with
// ctx's error when ctx is done.
func CountTree(ctx context.Context, dir string, include func(lang string) bool) (Counts, error) {
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		return Counts{}, fmt.Errorf("open: %w", err)
	}
	head, err := repo.Head()
	if err != nil {
		return Counts{}, fmt.Errorf("head: %w", err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return Counts{}, fmt.Errorf("head commit: %w", err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return Counts{}, fmt.Errorf("tree: %w", err)
	}
	counts := Counts{Languages: map[string]Lines{}}
	skip := func(size int64) {
		counts.Skipped.Files++
		counts.Skipped.Bytes += size
	}
	walker := object.NewTreeWalker(tree, true, nil)
	defer walker.Close()
	for {
		if err := ctx.Err(); err != nil {
			return counts, err
		}
		name, entry, err := walker.Next()
		if errors.Is(err, io.EOF) {
			return counts, nil
		}
		if err != nil {
			return counts, fmt.Errorf("walk: %w", err)
		}
		if entry.Mode != filemode.Regular && entry.Mode != filemode.Executable {
			continue
		}
		blob, err := repo.BlobObject(entry.Hash)
		if err != nil {
			return counts, fmt.Errorf("blob %s: %w", entry.Hash, err)
		}
		if ExcludedPath(name) || blob.Size > MaxCountedSize {
			skip(blob.Size)
			continue
		}
		content, binary, err := readSource(blob)
		if err != nil {
			return counts, fmt.Errorf("blob %s: %w", entry.Hash, err)
		}
		if binary {
			skip(blob.Size)
			continue
		}
		lang, lines, ok := CountFile(name, content)
		if !ok || (include != nil && !include(lang)) {
			skip(blob.Size)
			continue
		}
		total := counts.Languages[lang]
		total.Add(lines)
		counts.Languages[lang] = total
	}
}

// readSource reads blob, unless its first BinarySniffSize bytes show it
// is binary: then binary is true and the rest is left unread.
func readSource(blob *object.Blob) (content []byte, binary bool, err error) {
	reader, err := blob.Reader()
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, reader.Close()) }()
	content = make([]byte, min(blob.Size, BinarySniffSize), max(blob.Size, 0))
	read, err := io.ReadFull(reader, content)
	content = content[:read]
	switch {
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF):
		return content, IsBinary(string(content)), nil
	case err != nil:
		return nil, false, err
	case IsBinary(string(content)):
		return nil, true, nil
	}
	buffer := bytes.NewBuffer(content)
	if _, err := buffer.ReadFrom(reader); err != nil {
		return nil, false, err
	}
	return buffer.Bytes(), false, nil
}
