//go:build linux

package integration

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/protocol"
)

// slowIndexFixture serves first immediately, then blocks the fake unearth
// until the returned release file exists. Released, it serves rest or, when
// fail is set, exits unsuccessfully.
func (fixture *realFZFFixture) slowIndexFixture(t *testing.T, first, rest []byte, fail bool) ([]string, string) {
	t.Helper()
	bin := filepath.Join(fixture.root, "slow-unearth-bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name string, paths ...[]byte) string {
		var stream bytes.Buffer
		for _, path := range paths {
			if err := binary.Write(&stream, binary.LittleEndian, uint32(len(path))); err != nil {
				t.Fatal(err)
			}
			_, _ = stream.Write(path)
		}
		target := filepath.Join(fixture.root, name)
		if err := os.WriteFile(target, stream.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		return target
	}
	firstPath, restPath := write("slow-first", first), write("slow-rest", rest)
	release := filepath.Join(fixture.root, "slow-release")
	t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o600) })
	finish := "exec /bin/cat \"$SLOW_REST\"\n"
	if fail {
		finish = "echo 'index not ready' >&2\nexit 3\n"
	}
	script := "#!/bin/sh\n/bin/cat \"$SLOW_FIRST\"\n" +
		"while [ ! -e \"$SLOW_RELEASE\" ]; do sleep 0.05; done\n" + finish
	if err := os.WriteFile(filepath.Join(bin, "unearth"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return []string{
		"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"SLOW_FIRST=" + firstPath, "SLOW_REST=" + restPath, "SLOW_RELEASE=" + release,
	}, release
}

func TestRealFZFStreamedSourceSwitchShowsRecordsEarlyAndCtrlFCancels(t *testing.T) {
	fixture := newRealFZFFixture(t, requireRealFZF(t), "streamed source switch")
	alpha := filepath.Join(fixture.cwd, "alpha.txt")
	if err := os.WriteFile(alpha, []byte("browser file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	environment, release := fixture.slowIndexFixture(t,
		[]byte(filepath.Join(fixture.cwd, "streamed-early.txt")),
		[]byte(filepath.Join(fixture.cwd, "streamed-late.txt")), false)

	term := fixture.startSized(t, protocol.PickerCP, environment, 120, 35)
	defer term.Close()
	term.WaitBarrier(testContext(t), barrier{Event: "fzf.start", Count: 1})

	sendAndWait(t, term, []byte{0x06}, barrier{Event: "callback.event", Operation: "sf", Count: 1})
	// The first record is visible while unearth is still blocked.
	waitForTerminalText(t, term, "streamed-early.txt")
	waitForTerminalText(t, term, "Loading index")

	beforeQuery := len(term.Output())
	if err := term.Send([]byte("streamed")); err != nil {
		t.Fatal(err)
	}
	waitForTerminalTextAfter(t, term, beforeQuery, "[I] streamed")

	beforeCancel := len(term.Output())
	sendAndWait(t, term, []byte{0x06}, barrier{Event: "callback.event", Operation: "sf", Count: 2})
	waitForTerminalTextAfter(t, term, beforeCancel, "alpha.txt")

	// Cancelling restores every key the stream gated, including Ctrl-Alt-F.
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	beforeFilesSearch := len(term.Output())
	sendAndWait(t, term, []byte{0x1b, 0x06}, barrier{Event: "callback.event", Operation: "fa", Count: 1})
	waitForTerminalTextAfter(t, term, beforeFilesSearch, "streamed-late.txt")
	beforeBrowser := len(term.Output())
	sendAndWait(t, term, []byte{0x06}, barrier{Event: "callback.event", Operation: "sf", Count: 3})
	waitForTerminalTextAfter(t, term, beforeBrowser, "alpha.txt")

	beforeBrowserQuery := len(term.Output())
	if err := term.Send([]byte("alpha.txt")); err != nil {
		t.Fatal(err)
	}
	waitForTerminalTextAfter(t, term, beforeBrowserQuery, "[I] alpha.txt")
	sendAndWait(t, term, keyEnter, barrier{Event: "callback.event", Operation: "en", Count: 1})
	if err := term.Wait(testContext(t)); err != nil {
		t.Fatal(err)
	}
	fixture.AssertAccepted(t, term, filepath.Base(alpha))
}

func TestRealFZFFilesOnlySwitchFiltersWhileIndexIsLoading(t *testing.T) {
	fixture := newRealFZFFixture(t, requireRealFZF(t), "streamed files-only switch")
	environment, release := fixture.slowIndexFixture(t,
		[]byte(filepath.Join(fixture.cwd, "early-file.txt")),
		[]byte(filepath.Join(fixture.cwd, "late-directory")+"/"), false)
	term := fixture.startSized(t, protocol.PickerCP, environment, 120, 35)
	defer term.Close()
	defer func() { _ = os.WriteFile(release, nil, 0o600) }()
	term.WaitBarrier(testContext(t), barrier{Event: "fzf.start", Count: 1})
	if err := term.Send([]byte{0x1b, 0x06}); err != nil {
		t.Fatal(err)
	}
	waitForTerminalText(t, term, "early-file.txt")
	beforeQuery := len(term.Output())
	if err := term.Send([]byte("late-directory")); err != nil {
		t.Fatal(err)
	}
	waitForTerminalTextAfter(t, term, beforeQuery, "0/1")

	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitForTerminalText(t, term, "Unearth · files only")
	beforeClear := len(term.Output())
	if err := term.Send(bytes.Repeat([]byte{0x7f}, len("late-directory"))); err != nil {
		t.Fatal(err)
	}
	waitForTerminalTextAfter(t, term, beforeClear, "1/1") // The late directory was excluded.
}

func TestRealFZFStreamedSourceSwitchFailureRestoresBrowserWithRetryHeader(t *testing.T) {
	fixture := newRealFZFFixture(t, requireRealFZF(t), "failed streamed source switch")
	alpha := filepath.Join(fixture.cwd, "alpha.txt")
	if err := os.WriteFile(alpha, []byte("browser file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	environment, release := fixture.slowIndexFixture(t,
		[]byte(filepath.Join(fixture.cwd, "streamed-early.txt")), nil, true)

	term := fixture.startSized(t, protocol.PickerCP, environment, 120, 35)
	defer term.Close()
	term.WaitBarrier(testContext(t), barrier{Event: "fzf.start", Count: 1})

	sendAndWait(t, term, []byte{0x06}, barrier{Event: "callback.event", Operation: "sf", Count: 1})
	waitForTerminalText(t, term, "streamed-early.txt")
	beforeFailure := len(term.Output())
	if err := os.WriteFile(release, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	term.WaitBarrier(testContext(t), barrier{Event: "callback.event", Operation: "il", Count: 1})
	waitForTerminalTextAfter(t, term, beforeFailure, "unavailable")
	waitForTerminalTextAfter(t, term, beforeFailure, "alpha.txt")

	beforeQuery := len(term.Output())
	if err := term.Send([]byte("alpha.txt")); err != nil {
		t.Fatal(err)
	}
	waitForTerminalTextAfter(t, term, beforeQuery, "[I] alpha.txt")
	sendAndWait(t, term, keyEnter, barrier{Event: "callback.event", Operation: "en", Count: 1})
	if err := term.Wait(testContext(t)); err != nil {
		t.Fatal(err)
	}
	fixture.AssertAccepted(t, term, filepath.Base(alpha))
}
