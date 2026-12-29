package service

import (
	"path/filepath"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
)

func TestBasePathWithRouteWildcardsIsNeverStored(t *testing.T) {
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	s := &SettingService{}

	for _, path := range []string{"a*b", "/a:b/"} {
		if err := s.SetBasePath(path); err == nil {
			t.Errorf("SetBasePath(%q) accepted a path Gin panics on", path)
		}
		t.Setenv("XUI_INIT_WEB_BASE_PATH", path)
		if got := initialBasePath(); got != "/" {
			t.Errorf("initialBasePath() with %q = %q, want /", path, got)
		}
	}
	if got, err := s.GetBasePath(); err != nil || got != "/" {
		t.Errorf("stored base path = %q (%v), want /", got, err)
	}
}
