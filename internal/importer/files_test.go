package importer

import (
	"mime"
	"testing"
)

// TestPageInstead - a page under a picture's address is one; what a
// script answers isn't known by its name, on a server that has a kind for
// it too.
func TestPageInstead(t *testing.T) {
	if err := mime.AddExtensionType(".php", "application/x-httpd-php"); err != nil {
		t.Fatal(err)
	}
	const page = "\n<!DOCTYPE html>\n<html><head><title>Not found</title></head></html>"
	for address, c := range map[string]struct {
		data string
		want bool
	}{
		"https://example.com/photo.jpg":         {page, true},
		"https://example.com/photo.JPG?v=2":     {page, true},
		"https://example.com/price.pdf":         {"<html lang=en>", true},
		"https://example.com/photo.png":         {"\x89PNG\r\n\x1a\n", false},
		"https://example.com/logo.svg":          {"<!-- drawn by hand --><svg></svg>", false},
		"https://example.com/about.html":        {page, false},
		"https://example.com/notes.txt":         {page, false},
		"https://example.com/photo.php?id=5":    {page, false},
		"https://example.com/download/42":       {page, false},
		"https://example.com/empty.jpg":         {"", false},
		"https://example.com/%zz/broken.jpg":    {page, false},
		"https://example.com/photo.unknownkind": {page, false},
	} {
		if got := pageInstead(address, []byte(c.data)); got != c.want {
			t.Errorf("%s with %.20q: %v, want %v", address, c.data, got, c.want)
		}
	}
}
