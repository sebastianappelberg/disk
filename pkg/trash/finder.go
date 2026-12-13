package trash

// Moving items to the macOS Trash through Finder via osascript. This file is
// untagged so it can be tested on any OS; only trash_darwin.go uses it.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ErrNotPermitted is matched (with errors.Is) when the user denied the
// terminal permission to control Finder.
var ErrNotPermitted = errors.New("not permitted to control Finder")

// ErrSymlink is matched by the error returned for a symbolic link. Links are
// refused because Finder may trash the link's target instead of the link.
var ErrSymlink = errors.New("symbolic links are not moved to the Trash")

// finderScript deletes every argument with Finder in one call. Paths arrive
// through argv and are never interpolated into the script source.
var finderScript = []string{
	`on run argv`,
	`set theItems to {}`,
	`repeat with p in argv`,
	`set end of theItems to (POSIX file (contents of p)) as alias`,
	`end repeat`,
	`with timeout of 110 seconds`,
	`tell application "Finder" to delete theItems`,
	`end timeout`,
	`end run`,
}

// osascriptArgs returns the osascript arguments that run finderScript on the
// given absolute paths. Absolute paths start with "/", so osascript never
// mistakes one for an option.
func osascriptArgs(paths []string) []string {
	args := make([]string, 0, 2*len(finderScript)+len(paths))
	for _, line := range finderScript {
		args = append(args, "-e", line)
	}
	return append(args, paths...)
}

// finderPut moves paths to the Trash by running finderScript with the given
// osascript binary, stopping it after timeout. Missing paths and symlinks are
// refused before anything is moved.
func finderPut(osascript string, timeout time.Duration, paths []string) error {
	abs := make([]string, 0, len(paths))
	for _, p := range paths {
		a, err := filepath.Abs(p)
		if err != nil {
			return err
		}
		info, err := os.Lstat(a)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link; not moving it to the Trash: %w", a, ErrSymlink)
		}
		abs = append(abs, a)
	}
	if len(abs) == 0 {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, osascript, osascriptArgs(abs)...)
	cmd.Stderr = &stderr
	err := cmd.Run()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		err = &FinderError{Msg: fmt.Sprintf("osascript did not finish within %s and was stopped; Finder may still move the items", timeout), Err: ctx.Err()}
	case errors.As(err, new(*exec.ExitError)):
		err = parseOsascriptError(stderr.String(), err)
	}
	if len(abs) > 1 {
		return fmt.Errorf("moving %d items to the Trash (some may already be in the Trash): %w", len(abs), err)
	}
	return fmt.Errorf("moving %q to the Trash: %w", abs[0], err)
}

// FinderError describes a failed osascript/Finder call.
type FinderError struct {
	Code int    // AppleScript error number, 0 if unknown
	Msg  string // human-readable description
	Err  error  // underlying error from running osascript
}

func (e *FinderError) Error() string {
	if e.Code != 0 {
		return fmt.Sprintf("finder: %s (%d)", e.Msg, e.Code)
	}
	return "finder: " + e.Msg
}

func (e *FinderError) Unwrap() error { return e.Err }

func (e *FinderError) Is(target error) bool {
	return target == ErrNotPermitted && e.Code == errCodeNotPermitted
}

const errCodeNotPermitted = -1743

var friendlyMessages = map[int]string{
	errCodeNotPermitted: "not allowed to control Finder; allow your terminal app under System Settings > Privacy & Security > Automation",
	-1712:               "Finder did not respond in time; it may still move the items to the Trash",
	-600:                "Finder is not running (are you logged in to the desktop?)",
	-10810:              "Finder could not be launched (are you logged in to the desktop?)",
	-128:                "cancelled by user",
	-43:                 "file not found",
}

var (
	errCodePattern   = regexp.MustCompile(`\((-?\d+)\)\s*$`)
	errPrefixPattern = regexp.MustCompile(`^(\d+:\d+:\s*)?(execution error:\s*)?`)
)

// parseOsascriptError turns osascript's stderr, typically
// "0:123: execution error: Finder got an error: ... (-1743)", into a FinderError.
func parseOsascriptError(stderr string, err error) *FinderError {
	msg := strings.TrimSpace(stderr)
	code := 0
	if m := errCodePattern.FindStringSubmatch(msg); m != nil {
		code, _ = strconv.Atoi(m[1])
		msg = strings.TrimSpace(strings.TrimSuffix(msg, m[0]))
	}
	msg = errPrefixPattern.ReplaceAllString(msg, "")
	if friendly, ok := friendlyMessages[code]; ok {
		msg = friendly
	}
	if msg == "" && err != nil {
		msg = err.Error()
	}
	return &FinderError{Code: code, Msg: msg, Err: err}
}
