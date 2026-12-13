package crossbind

import (
	"strings"
	"text/template"
)

// newTemplate parses text as the template name, with the functions that the templates call:
//
//   - join, strings.Join.
//   - comment, which turns text into lines of comment that start with the prefix, such as "//" or "///".
//   - include, which executes the template of a name with data to a string, to be piped to another function.
//   - indent, which puts width spaces before each line that is not empty.
func newTemplate(name, text string) *template.Template {
	tmpl := template.New(name)
	tmpl.Funcs(template.FuncMap{
		"join":    strings.Join,
		"comment": comment,
		// A closure, as it executes the templates of tmpl itself.
		"include": func(name string, data any) (string, error) {
			var out strings.Builder
			err := tmpl.ExecuteTemplate(&out, name, data)
			return out.String(), err
		},
		"indent": indent,
	})
	return template.Must(tmpl.Parse(text))
}

// comment turns text into lines of comment that start with prefix, with no spaces after a prefix of a blank line.
func comment(prefix, text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = strings.TrimRight(line, " \t")
		if line == "" {
			lines[i] = prefix
		} else {
			lines[i] = prefix + " " + line
		}
	}
	return strings.Join(lines, "\n")
}

// indent puts width spaces before each line of text that is not empty.
func indent(width int, text string) string {
	pad := strings.Repeat(" ", width)
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = pad + line
		}
	}
	return strings.Join(lines, "\n")
}
