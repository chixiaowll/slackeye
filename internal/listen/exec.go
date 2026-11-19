package listen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// execQueueSize bounds commands waiting to run. When a burst outruns the
// command, the newest lines are dropped (and logged) rather than stalling
// the websocket.
const execQueueSize = 256

// Executor runs a shell command once per emitted line, one at a time and in
// order, off the listener's writer goroutine. The line is passed on stdin and
// key fields as SLACK_* environment variables. The command's own output goes
// to log so stdout stays pure JSON Lines.
type Executor struct {
	command string
	timeout time.Duration
	log     io.Writer

	queue chan []byte
	done  chan struct{}
	once  sync.Once
}

// NewExecutor starts the worker. Call Close to finish queued commands.
func NewExecutor(command string, timeout time.Duration, log io.Writer) *Executor {
	e := &Executor{
		command: command,
		timeout: timeout,
		log:     log,
		queue:   make(chan []byte, execQueueSize),
		done:    make(chan struct{}),
	}
	go e.loop()
	return e
}

// Submit queues one line; it never blocks.
func (e *Executor) Submit(line []byte) {
	cp := append([]byte(nil), line...)
	select {
	case e.queue <- cp:
	default:
		fmt.Fprintf(e.log, "[slackeye listen] exec queue full, dropped: %.120s\n", cp)
	}
}

// Close stops accepting lines and waits for queued commands to finish.
func (e *Executor) Close() {
	e.once.Do(func() { close(e.queue) })
	<-e.done
}

func (e *Executor) loop() {
	defer close(e.done)
	for line := range e.queue {
		e.run(line)
	}
}

func (e *Executor) run(line []byte) {
	ctx, cancel := context.WithTimeout(context.Background(), e.timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", e.command)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", e.command)
	}
	cmd.Stdin = bytes.NewReader(append(line, '\n'))
	cmd.Stdout = e.log
	cmd.Stderr = e.log
	cmd.Env = append(os.Environ(), EventEnv(line)...)
	killTree(cmd)
	// Backstop: stop waiting on pipes a stray descendant might still hold.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			err = fmt.Errorf("timed out after %s", e.timeout)
		}
		fmt.Fprintf(e.log, "[slackeye listen] exec failed: %v\n", err)
	}
}

// EventEnv exposes the commonly needed fields of an emitted line as
// environment variables, so simple hooks need no JSON parsing.
func EventEnv(line []byte) []string {
	var f struct {
		Type      string `json:"type"`
		Subtype   string `json:"subtype"`
		Channel   any    `json:"channel"`
		User      any    `json:"user"`
		TS        string `json:"ts"`
		ThreadTS  string `json:"thread_ts"`
		Text      string `json:"text"`
		Permalink string `json:"permalink"`
		UserName  string `json:"user_name"`
		ChanName  string `json:"channel_name"`
		TextPlain string `json:"text_plain"`
		Files     []struct {
			Path string `json:"path"`
		} `json:"files"`
		IsDM      bool `json:"is_dm"`
		IsMention bool `json:"is_mention"`
		FromSelf  bool `json:"from_self"`
		Error     any  `json:"error"`
	}
	_ = json.Unmarshal(line, &f)
	var paths []string
	for _, file := range f.Files {
		if file.Path != "" {
			paths = append(paths, file.Path)
		}
	}
	str := func(v any) string {
		switch t := v.(type) {
		case string:
			return t
		case map[string]any:
			if id, ok := t["id"].(string); ok {
				return id
			}
		}
		return ""
	}
	return []string{
		"SLACK_EVENT_TYPE=" + f.Type,
		"SLACK_SUBTYPE=" + f.Subtype,
		"SLACK_CHANNEL=" + str(f.Channel),
		"SLACK_USER=" + str(f.User),
		"SLACK_TS=" + f.TS,
		"SLACK_THREAD_TS=" + f.ThreadTS,
		"SLACK_TEXT=" + f.Text,
		"SLACK_PERMALINK=" + f.Permalink,
		"SLACK_USER_NAME=" + f.UserName,
		"SLACK_CHANNEL_NAME=" + f.ChanName,
		"SLACK_TEXT_PLAIN=" + f.TextPlain,
		"SLACK_IS_DM=" + strconv.FormatBool(f.IsDM),
		"SLACK_IS_MENTION=" + strconv.FormatBool(f.IsMention),
		"SLACK_FROM_SELF=" + strconv.FormatBool(f.FromSelf),
		"SLACK_ERROR=" + str(f.Error),
		"SLACK_FILE_COUNT=" + strconv.Itoa(len(f.Files)),
		"SLACK_FILE_PATHS=" + strings.Join(paths, "\n"),
	}
}
