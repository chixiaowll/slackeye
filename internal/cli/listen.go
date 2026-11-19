package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/chixiaowll/slackeye/internal/auth"
	"github.com/chixiaowll/slackeye/internal/listen"
)

func newListenCmd() *cobra.Command {
	var (
		types         string
		mentionsOrDMs bool
		includeBots   bool
		allSubtypes   bool
		includeSelf   bool
		execCmd       string
		execTimeout   time.Duration
		resolveNames  bool
		downloadDir   string
		maxDownload   int64
	)
	cmd := &cobra.Command{
		Use:   "listen",
		Short: "Stream real-time events as JSON Lines (RTM websocket)",
		Long: `Open a real-time websocket to Slack (rtm.connect) and print each event
as one JSON object per line on stdout. Diagnostics go to stderr.

Control lines: {"type":"_connected"}, {"type":"_reconnected"}, and
{"type":"_auth_error"} / {"type":"_connect_error"} (both followed by a
non-zero exit). Enterprise Grid org-level sessions are not supported: Slack
refuses rtm.connect there (enterprise_is_restricted). Read-only: never sends
messages, marks read, or reacts.

Message lines carry a "permalink" to open the message in Slack, and (unless
--resolve-names=false) "user_name", "channel_name" (not for DMs) and
"text_plain" (text with <@U…>, <#C…>, links rendered readable). Names are
looked up once per ID and cached; a failed lookup just omits the field.

Uploads (images, PDFs, ...) are listed in "files" (id, name, mimetype, size,
url_private, permalink); text_plain gets "[image: a.png]" / "[file: b.pdf]"
markers so upload-only messages are readable. With --download-dir each file
is downloaded before its line is printed and gets a local "path" (or an
"error", e.g. larger than --max-download-size).

--exec runs a shell command for every emitted line (control lines included),
one at a time in order. The line is on the command's stdin; common fields are
also in env vars: SLACK_EVENT_TYPE, SLACK_SUBTYPE, SLACK_CHANNEL, SLACK_USER,
SLACK_TS, SLACK_THREAD_TS, SLACK_TEXT, SLACK_TEXT_PLAIN, SLACK_PERMALINK,
SLACK_USER_NAME, SLACK_CHANNEL_NAME, SLACK_FILE_COUNT, SLACK_FILE_PATHS
(newline-separated local paths), SLACK_IS_DM,
SLACK_IS_MENTION, SLACK_FROM_SELF, SLACK_ERROR. The command's output goes to
stderr; stdout stays JSON Lines. Example:

  slackeye listen --mentions-or-dms --exec 'ccdesk notify "Slack" "$SLACK_TEXT" --link "$SLACK_PERMALINK"'`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, _, err := auth.ResolveClient(workspaceFlag)
			if err != nil {
				return err
			}
			if execCmd != "" && execTimeout <= 0 {
				return fmt.Errorf("--exec-timeout must be positive")
			}
			filter := listen.Filter{
				Types:         listen.ParseTypes(types),
				MentionsOrDMs: mentionsOrDMs,
				IncludeBots:   includeBots,
				AllSubtypes:   allSubtypes,
				IncludeSelf:   includeSelf,
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			l := listen.NewListener(client, filter, os.Stdout, os.Stderr)
			l.SetPermalinkBase(client.WorkspaceURL())
			l.SetResolveNames(resolveNames)
			if downloadDir != "" {
				if err := l.SetDownloadDir(downloadDir, maxDownload); err != nil {
					return fmt.Errorf("--download-dir: %w", err)
				}
			}
			if execCmd != "" {
				ex := listen.NewExecutor(execCmd, execTimeout, os.Stderr)
				defer ex.Close()
				l.SetHook(ex.Submit)
			}
			return l.Run(ctx)
		},
	}
	cmd.Flags().StringVar(&types, "types", "message", "Comma-separated event types to emit (empty = all)")
	cmd.Flags().BoolVar(&mentionsOrDMs, "mentions-or-dms", false,
		"Only messages in DMs / group DMs or that @-mention you")
	cmd.Flags().BoolVar(&includeBots, "include-bots", true, "Include bot messages")
	cmd.Flags().BoolVar(&includeSelf, "include-self", false,
		"With --mentions-or-dms, also emit your own messages in channels/threads (from_self: true), e.g. to track your replies")
	cmd.Flags().BoolVar(&allSubtypes, "all-subtypes", false,
		"Also emit message_changed / message_deleted / join etc.")
	cmd.Flags().BoolVar(&resolveNames, "resolve-names", true,
		"Add user_name / channel_name / text_plain to message lines")
	cmd.Flags().StringVar(&downloadDir, "download-dir", "",
		"Download message files into this directory and add their local \"path\"")
	cmd.Flags().Int64Var(&maxDownload, "max-download-size", listen.DefaultMaxDownloadBytes,
		"Skip downloading files larger than this many bytes")
	cmd.Flags().StringVar(&execCmd, "exec", "",
		"Shell command to run for each emitted line (line on stdin, fields in SLACK_* env vars)")
	cmd.Flags().DurationVar(&execTimeout, "exec-timeout", time.Minute, "Kill an --exec command after this long")
	return cmd
}
