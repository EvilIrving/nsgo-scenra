package flowfile

import "strings"

// Spans returns the inline span runs of a rich element, or nil when el is
// not a rich block or holds no spans.
func (el Element) Spans() []Element {
	if el.Kind != "rich" || len(el.Children) == 0 {
		return nil
	}
	var out []Element
	for _, child := range el.Children {
		if child.Kind == "span" {
			out = append(out, child)
		}
	}
	return out
}

// RichText returns the concatenated text of a rich element's span runs,
// resolving localized messages with say when non-nil and a span sets key=.
// It returns "" for a non-rich element.
func (el Element) RichText(say func(key, fallback string) string) string {
	if el.Kind != "rich" || len(el.Children) == 0 {
		return ""
	}
	var b strings.Builder
	for _, child := range el.Children {
		if child.Kind != "span" {
			continue
		}
		text := child.Text
		if say != nil {
			if key := child.Attr("key"); key != "" {
				text = say(key, text)
			}
		}
		b.WriteString(text)
	}
	return b.String()
}
