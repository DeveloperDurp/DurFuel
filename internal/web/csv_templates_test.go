package web

import "testing"

func TestCSVTemplates_parse_all_named_views(t *testing.T) {
	// Given
	// When
	templates := csvTemplateSet()

	// Then
	for _, name := range []string{"csv-page", "csv-preview", "csv-error"} {
		if templates.Lookup(name) == nil {
			t.Fatalf("template %q was not parsed", name)
		}
	}
}
