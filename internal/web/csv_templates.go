package web

import (
	"embed"
	"html/template"
)

//go:embed templates/csv.html
var csvTemplates embed.FS

func csvTemplateSet() *template.Template {
	return template.Must(template.New("csv").Funcs(template.FuncMap{
		"add": func(left, right int) int { return left + right },
	}).ParseFS(csvTemplates, "templates/csv.html"))
}
