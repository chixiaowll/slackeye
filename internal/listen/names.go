package listen

import (
	"regexp"
	"strings"
)

// NameResolver is optionally implemented by the Connector (the Slack client
// does) to turn user and channel IDs into display names.
type NameResolver interface {
	UserDisplayName(userID string) (string, error)
	ConversationName(channelID string) (string, error)
}

// names resolves and caches IDs → names. Runs on the writer goroutine only.
type names struct {
	r        NameResolver
	call     func(func() (string, error)) (string, error)
	logf     func(format string, args ...any)
	users    map[string]string
	channels map[string]string
}

func (n *names) user(id string) string {
	return n.lookup(n.users, id, "users.info", n.r.UserDisplayName)
}

func (n *names) channel(id string) string {
	return n.lookup(n.channels, id, "conversations.info", n.r.ConversationName)
}

func (n *names) lookup(cache map[string]string, id, method string, fetch func(string) (string, error)) string {
	if id == "" {
		return ""
	}
	if v, ok := cache[id]; ok {
		return v
	}
	v, err := n.call(func() (string, error) { return fetch(id) })
	if err != nil {
		// Not cached: retry on the next event instead of losing the name for the session.
		n.logf("%s %s: %v", method, id, err)
		return ""
	}
	cache[id] = v
	return v
}

// enrich fills the optional name fields of a message record.
func (n *names) enrich(rec *Record, botName string) {
	if rec.User != "" {
		rec.UserName = n.user(rec.User)
	} else if botName != "" {
		rec.UserName = botName
	}
	if !rec.IsDM && rec.Channel != "" {
		rec.ChannelName = n.channel(rec.Channel)
	}
	if rec.Text != "" {
		rec.TextPlain = PlainText(rec.Text, n.user, n.channel)
	}
}

var slackTokenRe = regexp.MustCompile(`<([^<>]+)>`)

// PlainText renders Slack mrkdwn markup as readable text: user and channel
// mentions become @name / #name, links show their label, special mentions
// become @here etc., and HTML entities are unescaped. userName and
// channelName may return "" when a name is unknown; the ID is kept then.
func PlainText(text string, userName, channelName func(id string) string) string {
	out := slackTokenRe.ReplaceAllStringFunc(text, func(tok string) string {
		inner := tok[1 : len(tok)-1]
		target, label, hasLabel := strings.Cut(inner, "|")
		switch {
		case strings.HasPrefix(target, "@"):
			id := target[1:]
			if n := userName(id); n != "" {
				return "@" + n
			}
			if hasLabel && label != "" {
				return "@" + strings.TrimPrefix(label, "@")
			}
			return "@" + id
		case strings.HasPrefix(target, "#"):
			id := target[1:]
			if hasLabel && label != "" {
				return "#" + label
			}
			if n := channelName(id); n != "" {
				return "#" + n
			}
			return "#" + id
		case strings.HasPrefix(target, "!"):
			if hasLabel && label != "" { // <!subteam^S1|@team>, <!date^…|fallback>
				return label
			}
			kw, _, _ := strings.Cut(target[1:], "^")
			return "@" + kw // <!here>, <!channel>, <!everyone>
		default: // links: <url|label> or <url>
			if hasLabel && label != "" {
				return label
			}
			return strings.TrimPrefix(target, "mailto:")
		}
	})
	return htmlUnescaper.Replace(out)
}

// Slack escapes only these three in message text.
var htmlUnescaper = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&amp;", "&")
