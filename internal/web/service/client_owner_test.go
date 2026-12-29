package service

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// seedOwnedClients stores clients in slice order; an empty owner means no device row.
func seedOwnedClients(t *testing.T) {
	t.Helper()
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-ui.db"))
	db := database.GetDB()
	for _, s := range []struct{ email, owner, device string }{
		{"zz-renamed", "amy@x", "Old MacBook"},
		{"bob@x", "", ""},
		{"Carol@x", "", ""},
		{"amy@x~1111", "amy@x", "Phone"},
		{"carol@x~2222", "carol@x", "Tablet"},
		{"aa-renamed", "bob@x", "Router"},
		{"dave", "", ""},
	} {
		client := model.ClientRecord{Email: s.email, Enable: true}
		if err := db.Create(&client).Error; err != nil {
			t.Fatalf("create client %s: %v", s.email, err)
		}
		if s.owner == "" {
			continue
		}
		device := model.Device{OwnerEmail: s.owner, Name: s.device, ClientId: client.Id}
		if err := db.Create(&device).Error; err != nil {
			t.Fatalf("create device for %s: %v", s.email, err)
		}
	}
}

func listOwned(t *testing.T, params ClientPageParams) *ClientPageResponse {
	t.Helper()
	page, err := (&ClientService{}).ListPaged(&InboundService{}, nil, params)
	if err != nil {
		t.Fatalf("ListPaged(%+v): %v", params, err)
	}
	return page
}

func slimEmails(items []ClientSlim) []string {
	emails := make([]string, 0, len(items))
	for _, item := range items {
		emails = append(emails, item.Email)
	}
	return emails
}

// Catches one person's devices being split apart by the owner sort across pages.
func TestListPagedSortsByOwnerAcrossPages(t *testing.T) {
	seedOwnedClients(t)
	for _, tc := range []struct {
		order string
		want  []string
	}{
		{"ascend", []string{"zz-renamed", "amy@x~1111", "bob@x", "aa-renamed", "Carol@x", "carol@x~2222", "dave"}},
		{"descend", []string{"dave", "Carol@x", "carol@x~2222", "bob@x", "aa-renamed", "zz-renamed", "amy@x~1111"}},
	} {
		t.Run(tc.order, func(t *testing.T) {
			var got []string
			for page := 1; page <= 4; page++ {
				got = append(got, slimEmails(listOwned(t, ClientPageParams{Page: page, PageSize: 2, Sort: "owner", Order: tc.order}).Items)...)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("pages = %v, want %v", got, tc.want)
			}
		})
	}
}

// Catches the search box missing the device name or owner, and rows without them.
func TestListPagedSearchesDeviceNameAndOwner(t *testing.T) {
	seedOwnedClients(t)
	for _, tc := range []struct {
		search string
		want   []string
	}{
		{"macbook", []string{"zz-renamed"}},
		{"amy@x", []string{"zz-renamed", "amy@x~1111"}},
	} {
		t.Run(tc.search, func(t *testing.T) {
			page := listOwned(t, ClientPageParams{Search: tc.search})
			if got := slimEmails(page.Items); !slices.Equal(got, tc.want) || page.Filtered != len(tc.want) {
				t.Fatalf("search %q = %v (filtered %d), want %v", tc.search, got, page.Filtered, tc.want)
			}
		})
	}
	first := listOwned(t, ClientPageParams{Search: "macbook"}).Items
	if len(first) != 1 || first[0].OwnerEmail != "amy@x" || first[0].DeviceName != "Old MacBook" {
		t.Fatalf("row = %+v, want owner amy@x and device Old MacBook", first)
	}
}
