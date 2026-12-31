package service

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
)

func attachmentCollectionAccount(t *testing.T, app *Service, name string) model.Account {
	t.Helper()
	accounts, err := app.ListAccounts(context.Background(), app.UserPrincipal())
	requireNoError(t, err)
	for _, account := range accounts {
		if account.Name == name {
			return account
		}
	}
	t.Fatalf("account %q not found", name)
	return model.Account{}
}

func TestAttachmentCollectionFiltersSourcesAndArchive(t *testing.T) {
	app := newTestService(t, true)
	user := app.UserPrincipal()
	work := attachmentCollectionAccount(t, app, "Aster Studio")
	personal := attachmentCollectionAccount(t, app, "Personal")
	personalFolders, err := app.ListFolders(t.Context(), user, personal.ID)
	requireNoError(t, err)
	var personalInboxID string
	for _, folder := range personalFolders {
		if folder.Role == "inbox" {
			personalInboxID = folder.ID
			break
		}
	}
	if personalInboxID == "" {
		t.Fatal("personal inbox folder not found")
	}

	options, err := app.AttachmentCollectionOptions(t.Context(), user)
	requireNoError(t, err)
	if len(options.Accounts) != 2 || options.Limits.MaxItems != maxAttachmentCollectionItems ||
		options.Limits.MaxArchiveBytes != maxAttachmentCollectionArchiveBytes {
		t.Fatalf("attachment collection options = %+v", options)
	}
	foundPersonalFolder := false
	for _, account := range options.Accounts {
		if account.ID == personal.ID {
			for _, folder := range account.Folders {
				if folder.ID == personalInboxID && folder.AttachmentCount == 1 {
					foundPersonalFolder = true
				}
			}
		}
	}
	if !foundPersonalFolder {
		t.Fatalf("attachment collection folders = %+v", options.Accounts)
	}
	if len(options.Senders) != 3 {
		t.Fatalf("attachment collection senders = %+v", options.Senders)
	}

	all, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{})
	requireNoError(t, err)
	if all.TotalCount != 3 || len(all.Items) != 3 || all.Truncated || all.TotalBytes <= 0 {
		t.Fatalf("all attachments = %+v", all)
	}
	pdfs, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns: []string{"*.PDF"},
	})
	requireNoError(t, err)
	if pdfs.TotalCount != 3 {
		t.Fatalf("pdf pattern count = %d, want 3", pdfs.TotalCount)
	}
	for _, item := range pdfs.Items {
		if !strings.HasSuffix(strings.ToLower(item.Filename), ".pdf") {
			t.Fatalf("pdf filter returned %q", item.Filename)
		}
	}
	plainSubstring, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns: []string{"invoice"},
	})
	requireNoError(t, err)
	if plainSubstring.TotalCount != 1 || plainSubstring.Items[0].Filename != "invoice-2814.pdf" ||
		plainSubstring.Items[0].AccountID != work.ID {
		t.Fatalf("plain filename filter = %+v", plainSubstring)
	}

	byAccount, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		SourceChannels: []string{"account:" + personal.ID},
	})
	requireNoError(t, err)
	if byAccount.TotalCount != 1 || byAccount.Items[0].Filename != "tickets.pdf" {
		t.Fatalf("account channel filter = %+v", byAccount)
	}
	byFolder, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		SourceChannels: []string{"folder:" + personalInboxID},
	})
	requireNoError(t, err)
	if byFolder.TotalCount != 1 || byFolder.Items[0].AccountID != personal.ID {
		t.Fatalf("folder channel filter = %+v", byFolder)
	}
	byAllMixed, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns:   []string{"*.pdf", "invoice"},
		SourceChannels: []string{"all", "account:" + work.ID},
	})
	requireNoError(t, err)
	if byAllMixed.TotalCount != 3 {
		t.Fatalf("all/mixed source filter = %+v", byAllMixed)
	}
	combined, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns:   []string{"*.pdf"},
		SourceChannels: []string{"account:" + work.ID},
	})
	requireNoError(t, err)
	if combined.TotalCount != 2 {
		t.Fatalf("combined attachment filter = %+v", combined)
	}

	archive, err := app.BuildAttachmentCollectionArchive(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns:   []string{"*.pdf"},
		SourceChannels: []string{"account:" + work.ID},
	})
	requireNoError(t, err)
	defer os.Remove(archive.Path)
	if archive.Size <= 0 || !strings.HasPrefix(archive.Filename, "openmailx-attachments-") ||
		!strings.HasSuffix(archive.Filename, ".zip") {
		t.Fatalf("archive metadata = %+v", archive)
	}
	data, err := os.ReadFile(archive.Path)
	requireNoError(t, err)
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	requireNoError(t, err)
	if len(reader.File) != 2 {
		t.Fatalf("archive entries = %d, want 2", len(reader.File))
	}
	for _, entry := range reader.File {
		if !strings.Contains(entry.Name, "Aster Studio") || !strings.Contains(entry.Name, "Inbox") ||
			strings.Contains(entry.Name, "..") {
			t.Fatalf("unexpected archive entry path %q", entry.Name)
		}
		file, err := entry.Open()
		requireNoError(t, err)
		content, readErr := io.ReadAll(file)
		_ = file.Close()
		requireNoError(t, readErr)
		if !bytes.HasPrefix(content, []byte("%PDF-1.4")) {
			t.Fatalf("archive entry %q content = %q", entry.Name, content)
		}
	}

	empty, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns: []string{"*.does-not-exist"},
	})
	requireNoError(t, err)
	if empty.TotalCount != 0 || len(empty.Items) != 0 {
		t.Fatalf("empty attachment result = %+v", empty)
	}
	_, err = app.BuildAttachmentCollectionArchive(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns: []string{"*.does-not-exist"},
	})
	requireErrorCode(t, err, "ATTACHMENT_COLLECTION_EMPTY")
}

func TestAttachmentCollectionRejectsInvalidAndForeignSources(t *testing.T) {
	app := newTestService(t, true)
	user := app.UserPrincipal()
	personal := attachmentCollectionAccount(t, app, "Personal")

	_, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		FilePatterns: []string{strings.Repeat("x", 201)},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	_, err = app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		SourceChannels: []string{"unknown:" + personal.ID},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	_, err = app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		SourceChannels: []string{"account:acct_missing"},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	apiPrincipal := createGrant(t, app, model.TierBasic)
	if _, err := app.QueryAttachmentCollection(t.Context(), apiPrincipal, AttachmentCollectionFilter{}); err == nil {
		t.Fatal("API token was allowed to enumerate an attachment collection")
	}
	if _, err := app.AttachmentCollectionOptions(t.Context(), apiPrincipal); err == nil {
		t.Fatal("API token was allowed to list attachment collection channels")
	}
	otherUser := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleUser}
	otherOptions, err := app.AttachmentCollectionOptions(t.Context(), otherUser)
	requireNoError(t, err)
	if len(otherOptions.Accounts) != 0 {
		t.Fatalf("other user attachment options = %+v", otherOptions)
	}
	_, err = app.QueryAttachmentCollection(t.Context(), otherUser, AttachmentCollectionFilter{
		SourceChannels: []string{"account:" + personal.ID},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
}

func TestAttachmentFilenameMatchingAndArchivePathSafety(t *testing.T) {
	for _, test := range []struct {
		name    string
		pattern string
		want    bool
	}{
		{"Invoice-2814.PDF", "*.pdf", true},
		{"invoice-2814.pdf", "invoice", true},
		{"invoice-2814.pdf", "invoice-*", true},
		{"invoice-2814.pdf", "invoice-?.pdf", false},
		{"report.pdf", "*.docx", false},
		{"anything.txt", "*", true},
	} {
		if got := filenameMatchesPatterns(test.name, []string{test.pattern}); got != test.want {
			t.Fatalf("match %q against %q = %v, want %v", test.name, test.pattern, got, test.want)
		}
	}
	patterns, err := normalizeAttachmentFilePatterns([]string{"*.pdf, invoice\n*.PDF；budget"})
	requireNoError(t, err)
	if len(patterns) != 3 {
		t.Fatalf("normalized patterns = %+v", patterns)
	}
	used := make(map[string]bool)
	item := AttachmentCollectionItem{
		AccountName: "Aster Studio", AccountEmail: "hello@aster.studio",
		FolderName: "Inbox", Filename: "../report.pdf",
	}
	first := uniqueArchivePath(item, used)
	second := uniqueArchivePath(item, used)
	if first == second || strings.Contains(first, "..") || strings.HasPrefix(first, "/") {
		t.Fatalf("archive paths = %q, %q", first, second)
	}
	if strings.Contains(first, `\`) || strings.Contains(first, ":") {
		t.Fatalf("archive path contains unsafe separators: %q", first)
	}
}

func TestAttachmentCollectionKeywordsSendersAndSelectedIDs(t *testing.T) {
	app := newTestService(t, true)
	user := app.UserPrincipal()
	work := attachmentCollectionAccount(t, app, "Aster Studio")
	personal := attachmentCollectionAccount(t, app, "Personal")

	for _, test := range []struct {
		name   string
		filter AttachmentCollectionFilter
		want   int
	}{
		{
			name:   "keyword matches filename and subject",
			filter: AttachmentCollectionFilter{Keywords: []string{"invoice"}},
			want:   1,
		},
		{
			name:   "keyword matches sender name",
			filter: AttachmentCollectionFilter{Keywords: []string{"maya"}},
			want:   1,
		},
		{
			name:   "keyword matches sender email",
			filter: AttachmentCollectionFilter{Keywords: []string{"tickets@rail.example"}},
			want:   1,
		},
		{
			name:   "keyword matches account name",
			filter: AttachmentCollectionFilter{Keywords: []string{"Aster Studio"}},
			want:   2,
		},
		{
			name:   "multiple keywords are combined with OR",
			filter: AttachmentCollectionFilter{Keywords: []string{"launch", "invoice"}},
			want:   2,
		},
		{
			name:   "keyword supports wildcards",
			filter: AttachmentCollectionFilter{Keywords: []string{"*.pdf"}},
			want:   3,
		},
		{
			name:   "sender email filter",
			filter: AttachmentCollectionFilter{SenderEmails: []string{"billing@paper.example"}},
			want:   1,
		},
		{
			name:   "sender email filter is case insensitive and supports wildcards",
			filter: AttachmentCollectionFilter{SenderEmails: []string{"*@RAIL.EXAMPLE"}},
			want:   1,
		},
		{
			name: "sender email combines with source channels",
			filter: AttachmentCollectionFilter{
				SenderEmails:   []string{"maya@fieldnotes.example"},
				SourceChannels: []string{"account:" + personal.ID},
			},
			want: 0,
		},
		{
			name: "keywords combine with sender emails",
			filter: AttachmentCollectionFilter{
				Keywords:     []string{"september"},
				SenderEmails: []string{"billing@paper.example"},
			},
			want: 1,
		},
		{
			name:   "filename patterns and sender emails combine",
			filter: AttachmentCollectionFilter{FilePatterns: []string{"*.pdf"}, SenderEmails: []string{"*@rail.example"}},
			want:   1,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := app.QueryAttachmentCollection(t.Context(), user, test.filter)
			requireNoError(t, err)
			if result.TotalCount != test.want {
				t.Fatalf("total count = %d, want %d (%+v)", result.TotalCount, test.want, result.Items)
			}
		})
	}

	all, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{})
	requireNoError(t, err)
	if len(all.Items) != 3 || all.Items[0].SenderEmail == "" || all.Items[0].SenderName == "" {
		t.Fatalf("all attachments missing sender metadata = %+v", all.Items)
	}
	selected, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		AttachmentIDs: []string{all.Items[0].AttachmentID},
	})
	requireNoError(t, err)
	if selected.TotalCount != 1 || selected.Items[0].AttachmentID != all.Items[0].AttachmentID {
		t.Fatalf("selected attachment filter = %+v", selected)
	}
	foreign, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		AttachmentIDs:  []string{all.Items[0].AttachmentID},
		SourceChannels: []string{"account:" + work.ID},
	})
	requireNoError(t, err)
	wantForeign := 0
	if all.Items[0].AccountID == work.ID {
		wantForeign = 1
	}
	if foreign.TotalCount != wantForeign {
		t.Fatalf("selected attachment combined with source channel = %+v, want %d", foreign, wantForeign)
	}
	tooManyIDs := make([]string, maxAttachmentCollectionSelectedIDs+1)
	for index := range tooManyIDs {
		tooManyIDs[index] = fmt.Sprintf("att_%d", index)
	}
	_, err = app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{
		AttachmentIDs: tooManyIDs,
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
}

func TestAttachmentCollectionFilterRules(t *testing.T) {
	app := newTestService(t, true)
	user := app.UserPrincipal()
	work := attachmentCollectionAccount(t, app, "Aster Studio")

	rules, err := app.ListAttachmentFilterRules(t.Context(), user)
	requireNoError(t, err)
	if len(rules) != 0 {
		t.Fatalf("initial attachment filter rules = %+v", rules)
	}

	created, err := app.CreateAttachmentFilterRule(t.Context(), user, CreateAttachmentFilterRuleInput{
		Name: "  发票 PDF  ",
		Filter: AttachmentCollectionFilter{
			FilePatterns:   []string{"*.PDF"},
			Keywords:       []string{"Invoice", "发票"},
			SenderEmails:   []string{"BILLING@paper.example"},
			SourceChannels: []string{"account:" + work.ID},
			AttachmentIDs:  []string{"ignored-for-reuse"},
		},
	})
	requireNoError(t, err)
	if created.ID == "" || created.Name != "发票 PDF" ||
		len(created.Filter.FilePatterns) != 1 || created.Filter.FilePatterns[0] != "*.pdf" ||
		len(created.Filter.Keywords) != 2 || created.Filter.Keywords[0] != "invoice" ||
		len(created.Filter.SenderEmails) != 1 || created.Filter.SenderEmails[0] != "billing@paper.example" ||
		len(created.Filter.SourceChannels) != 1 || created.Filter.SourceChannels[0] != "account:"+work.ID ||
		len(created.Filter.AttachmentIDs) != 0 {
		t.Fatalf("created filter rule = %+v", created)
	}

	replaced, err := app.CreateAttachmentFilterRule(t.Context(), user, CreateAttachmentFilterRuleInput{
		Name:   "发票 PDF",
		Filter: AttachmentCollectionFilter{Keywords: []string{"tickets"}},
	})
	requireNoError(t, err)
	if replaced.ID != created.ID || len(replaced.Filter.Keywords) != 1 || replaced.Filter.Keywords[0] != "tickets" {
		t.Fatalf("replaced filter rule = %+v", replaced)
	}
	rules, err = app.ListAttachmentFilterRules(t.Context(), user)
	requireNoError(t, err)
	if len(rules) != 1 || rules[0].ID != created.ID || rules[0].Filter.Keywords[0] != "tickets" {
		t.Fatalf("stored attachment filter rules = %+v", rules)
	}

	_, err = app.CreateAttachmentFilterRule(t.Context(), user, CreateAttachmentFilterRuleInput{
		Name: "", Filter: AttachmentCollectionFilter{Keywords: []string{"invoice"}},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")
	_, err = app.CreateAttachmentFilterRule(t.Context(), user, CreateAttachmentFilterRuleInput{
		Name: "bad source", Filter: AttachmentCollectionFilter{SourceChannels: []string{"account:acct_missing"}},
	})
	requireErrorCode(t, err, "VALIDATION_ERROR")

	otherUser := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleUser}
	otherRules, err := app.ListAttachmentFilterRules(t.Context(), otherUser)
	requireNoError(t, err)
	if len(otherRules) != 0 {
		t.Fatalf("other user filter rules = %+v", otherRules)
	}
	requireErrorCode(t, app.DeleteAttachmentFilterRule(t.Context(), otherUser, created.ID), "NOT_FOUND")
	apiPrincipal := createGrant(t, app, model.TierBasic)
	if _, err := app.ListAttachmentFilterRules(t.Context(), apiPrincipal); err == nil {
		t.Fatal("API token was allowed to list attachment filter rules")
	}
	if _, err := app.CreateAttachmentFilterRule(t.Context(), apiPrincipal, CreateAttachmentFilterRuleInput{
		Name: "token rule", Filter: AttachmentCollectionFilter{Keywords: []string{"invoice"}},
	}); err == nil {
		t.Fatal("API token was allowed to create an attachment filter rule")
	}

	requireNoError(t, app.DeleteAttachmentFilterRule(t.Context(), user, created.ID))
	rules, err = app.ListAttachmentFilterRules(t.Context(), user)
	requireNoError(t, err)
	if len(rules) != 0 {
		t.Fatalf("filter rules after delete = %+v", rules)
	}
	requireErrorCode(t, app.DeleteAttachmentFilterRule(t.Context(), user, created.ID), "NOT_FOUND")
}

func TestAttachmentDownloadHistory(t *testing.T) {
	app := newTestService(t, true)
	user := app.UserPrincipal()
	now := testEpoch
	app.clock = func() time.Time { return now }

	all, err := app.QueryAttachmentCollection(t.Context(), user, AttachmentCollectionFilter{})
	requireNoError(t, err)
	if len(all.Items) != 3 {
		t.Fatalf("fixture attachments = %+v", all.Items)
	}
	invoice := all.Items[0]
	tickets := all.Items[0]
	for _, item := range all.Items {
		if item.Filename == "invoice-2814.pdf" {
			invoice = item
		}
		if item.Filename == "tickets.pdf" {
			tickets = item
		}
	}

	requireNoError(t, app.RecordAttachmentDownload(t.Context(), user, invoice.AttachmentID))
	history, err := app.SearchAttachmentDownloads(t.Context(), user, "", 100)
	requireNoError(t, err)
	if len(history) != 1 || history[0].AttachmentID != invoice.AttachmentID ||
		history[0].DownloadCount != 1 || !history[0].Available ||
		history[0].SenderEmail != "billing@paper.example" || history[0].SenderName != "Paper Supply" {
		t.Fatalf("download history = %+v", history)
	}

	for _, test := range []struct {
		query string
		want  int
	}{
		{"billing", 1},
		{"paper.example", 1},
		{"september", 1},
		{"invoice-2814", 1},
		{"Aster Studio", 1},
		{"paper.example september", 1},
		{"paper.example tickets", 0},
		{"missing", 0},
	} {
		matches, err := app.SearchAttachmentDownloads(t.Context(), user, test.query, 100)
		requireNoError(t, err)
		if len(matches) != test.want {
			t.Fatalf("download search %q = %d records, want %d", test.query, len(matches), test.want)
		}
	}

	now = testEpoch.Add(time.Hour)
	requireNoError(t, app.RecordAttachmentDownload(t.Context(), user, invoice.AttachmentID))
	requireNoError(t, app.RecordAttachmentDownload(t.Context(), user, tickets.AttachmentID))
	history, err = app.SearchAttachmentDownloads(t.Context(), user, "", 100)
	requireNoError(t, err)
	if len(history) != 2 || history[0].AttachmentID != tickets.AttachmentID ||
		history[0].DownloadCount != 1 || history[1].DownloadCount != 2 ||
		!history[0].DownloadedAt.Equal(now) {
		t.Fatalf("ordered download history = %+v", history)
	}

	if _, err := app.store.DB().ExecContext(t.Context(), "DELETE FROM mail_attachments WHERE id = ?", invoice.AttachmentID); err != nil {
		t.Fatalf("delete original attachment: %v", err)
	}
	history, err = app.SearchAttachmentDownloads(t.Context(), user, "invoice", 100)
	requireNoError(t, err)
	if len(history) != 1 || history[0].Available || history[0].Filename != "invoice-2814.pdf" {
		t.Fatalf("history after attachment removal = %+v", history)
	}

	otherUser := model.Principal{Kind: "user", ID: "other-user", OwnerID: "other-user", Role: model.RoleUser}
	otherHistory, err := app.SearchAttachmentDownloads(t.Context(), otherUser, "", 100)
	requireNoError(t, err)
	if len(otherHistory) != 0 {
		t.Fatalf("other user download history = %+v", otherHistory)
	}
	apiPrincipal := createGrant(t, app, model.TierBasic)
	if _, err := app.SearchAttachmentDownloads(t.Context(), apiPrincipal, "", 100); err == nil {
		t.Fatal("API token was allowed to search download history")
	}
}
