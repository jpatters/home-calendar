package agent

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// citations takes sources out of a reply as the model writes it. Web search
// answers cite their pages inline, like "([site](https://...))", and the
// model sometimes writes a markdown link, a bare URL or a private-use
// citation marker; none of that is worth saying aloud. Text that could be
// the start of one is held back until it is clear, so a source split across
// pieces is still caught. The space before a source goes with it.
type citations struct {
	held string
}

// maxLinkLabel bounds how long "[" is held waiting for "](" before it is
// taken as an ordinary bracket.
const maxLinkLabel = 200

const (
	markStart = '\ue200'
	markEnd   = '\ue201'
)

type spanKind int

const (
	notSpan spanKind = iota
	maybeSpan
	isSpan
)

// write takes the next piece of the reply and returns what is now known not
// to be a source.
func (c *citations) write(delta string) string {
	c.held += delta
	return c.take(false)
}

// flush returns whatever is still held, less any source left unfinished.
func (c *citations) flush() string { return c.take(true) }

func (c *citations) take(final bool) string {
	s := c.held
	var out strings.Builder
	i := 0
	for i < len(s) {
		r, size := utf8.DecodeRuneInString(s[i:])
		if unicode.IsSpace(r) {
			j := i + len(s[i:]) - len(strings.TrimLeftFunc(s[i:], unicode.IsSpace))
			if j == len(s) && !final {
				break
			}
			n, kind := span(s[j:], final)
			if kind == maybeSpan {
				break
			}
			if kind == isSpan {
				i = j + n
				continue
			}
			out.WriteString(s[i:j])
			i = j
			continue
		}
		n, kind := span(s[i:], final)
		if kind == maybeSpan {
			break
		}
		if kind == isSpan {
			i += n
			continue
		}
		out.WriteString(s[i : i+size])
		i += size
	}
	c.held = s[i:]
	return out.String()
}

// span says whether s starts with a source, and if so how long it is. A
// source that s may yet turn out to start is maybeSpan, unless final, when
// s is all there is.
func span(s string, final bool) (int, spanKind) {
	switch {
	case s == "":
		return 0, notSpan
	case strings.HasPrefix(s, string(markStart)):
		if end := strings.IndexRune(s, markEnd); end >= 0 {
			return end + utf8.RuneLen(markEnd), isSpan
		}
		if len(s) > maxLinkLabel {
			return utf8.RuneLen(markStart), isSpan
		}
		return undecided(s, final, isSpan)
	case s[0] == '(':
		return group(s, final)
	case s[0] == '[':
		return link(s, final)
	case s[0] == 'h':
		return url(s, final)
	}
	return 0, notSpan
}

// undecided is maybeSpan while more may come, and otherwise atEnd.
func undecided(s string, final bool, atEnd spanKind) (int, spanKind) {
	if !final {
		return 0, maybeSpan
	}
	if atEnd == isSpan {
		return len(s), isSpan
	}
	return 0, notSpan
}

// group matches web search's inline citation at the start of s: one or more
// markdown links in brackets, like "([a](u))" or "([a](u), [b](v))".
func group(s string, final bool) (int, spanKind) {
	i := 1
	for {
		if i == len(s) {
			return undecided(s, final, notSpan)
		}
		if s[i] != '[' {
			return 0, notSpan
		}
		n, kind := link(s[i:], final)
		if kind != isSpan {
			return n, kind
		}
		i += n
		i += len(s[i:]) - len(strings.TrimLeft(s[i:], ",; "))
		switch {
		case i == len(s):
			return undecided(s, final, isSpan)
		case s[i] == ')':
			return i + 1, isSpan
		}
	}
}

// link matches a markdown link, "[label](url)", at the start of s.
func link(s string, final bool) (int, spanKind) {
	close := strings.IndexAny(s, "]\n")
	switch {
	case close < 0 && len(s) > maxLinkLabel:
		return 0, notSpan
	case close < 0:
		return undecided(s, final, notSpan)
	case s[close] == '\n':
		return 0, notSpan
	case close+1 == len(s):
		return undecided(s, final, notSpan)
	case s[close+1] != '(':
		return 0, notSpan
	}
	depth := 0
	for i, r := range s[close+2:] {
		switch {
		case unicode.IsSpace(r):
			return 0, notSpan
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case r == ')':
			return close + 2 + i + 1, isSpan
		}
	}
	return undecided(s, final, isSpan)
}

// url matches a bare http or https URL at the start of s, less any
// punctuation that ends the sentence after it.
func url(s string, final bool) (int, spanKind) {
	scheme := ""
	for _, p := range []string{"https://", "http://"} {
		if strings.HasPrefix(s, p) {
			scheme = p
			break
		}
		if strings.HasPrefix(p, s) {
			return undecided(s, final, notSpan)
		}
	}
	if scheme == "" {
		return 0, notSpan
	}
	end := strings.IndexFunc(s, unicode.IsSpace)
	if end < 0 {
		if !final {
			return 0, maybeSpan
		}
		end = len(s)
	}
	return len(strings.TrimRight(s[:end], `.,!?;:'")`)), isSpan
}
