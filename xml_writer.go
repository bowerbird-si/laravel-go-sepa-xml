package sepaxml

import "strings"

const (
	xmlDeclaration = "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n"
	xsiNamespace   = "http://www.w3.org/2001/XMLSchema-instance"
)

type xmlAttribute struct {
	name, value string
}

type xmlWriter struct {
	output               strings.Builder
	depth, maxBytes      int
	err                  *Error
	payment, transaction int
}

func (w *xmlWriter) fail(err *Error) {
	if w.err == nil && err != nil {
		w.err = err.at(w.payment, w.transaction)
	}
}

func (w *xmlWriter) append(s string) {
	if w.err != nil {
		return
	}
	if len(s) > w.maxBytes-w.output.Len() {
		w.fail(problem(ErrLimitExceeded, "XML", "document exceeds the byte limit"))
		return
	}
	w.output.WriteString(s)
}

func (w *xmlWriter) escaped(value string, attribute bool) {
	start := 0
	for i := 0; i < len(value) && w.err == nil; i++ {
		var replacement string
		switch value[i] {
		case '&':
			replacement = "&amp;"
		case '<':
			replacement = "&lt;"
		case '>':
			replacement = "&gt;"
		case '"':
			if attribute {
				replacement = "&quot;"
			}
		case '\'':
			if attribute {
				replacement = "&apos;"
			}
		case '\r':
			replacement = "&#13;"
		case '\n':
			if attribute {
				replacement = "&#10;"
			}
		case '\t':
			if attribute {
				replacement = "&#9;"
			}
		}
		if replacement != "" {
			w.append(value[start:i])
			w.append(replacement)
			start = i + 1
		}
	}
	w.append(value[start:])
}

func (w *xmlWriter) indent() {
	for range w.depth {
		w.append("  ")
	}
}

func (w *xmlWriter) tag(tag string, attributes []xmlAttribute) {
	w.indent()
	w.append("<")
	w.append(tag)
	for _, a := range attributes {
		w.append(" ")
		w.append(a.name)
		w.append("=\"")
		w.escaped(a.value, true)
		w.append("\"")
	}
	w.append(">")
}

func (w *xmlWriter) open(tag string, attributes ...xmlAttribute) {
	w.tag(tag, attributes)
	w.append("\n")
	w.depth++
}

func (w *xmlWriter) close(tag string) {
	w.depth--
	w.indent()
	w.append("</")
	w.append(tag)
	w.append(">\n")
}

func (w *xmlWriter) leaf(tag, value string, attributes ...xmlAttribute) {
	w.tag(tag, attributes)
	w.escaped(value, false)
	w.append("</")
	w.append(tag)
	w.append(">\n")
}
