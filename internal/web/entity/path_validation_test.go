package entity

import (
	"strings"
	"testing"
)

func TestPathHasForbiddenChar(t *testing.T) {
	valid := []string{
		"",
		"/",
		"/sub/",
		"/json/",
		"/a/b/c/",
		"/My-Path_123/",
	}
	for _, p := range valid {
		if pathHasForbiddenChar(p) {
			t.Errorf("pathHasForbiddenChar(%q) = true, want false", p)
		}
	}

	invalid := []string{
		"/sub path/",
		"/back\\slash/",
		"/tab\there/",
		"/new\nline/",
		"/\x7f/",
	}
	for _, p := range invalid {
		if !pathHasForbiddenChar(p) {
			t.Errorf("pathHasForbiddenChar(%q) = false, want true", p)
		}
	}
}

// Gin panics when a static route is registered under a path holding ':' or '*'.
func TestCheckValidRejectsRouteWildcardsInTheBasePath(t *testing.T) {
	for _, path := range []string{"/a*b/", "/a:b/"} {
		s := &AllSetting{WebPort: 2053, WebBasePath: path}
		if err := s.CheckValid(); err == nil || !strings.Contains(err.Error(), "URI path contains an invalid character") {
			t.Errorf("CheckValid(%q) = %v, want the invalid-character error", path, err)
		}
	}
}
