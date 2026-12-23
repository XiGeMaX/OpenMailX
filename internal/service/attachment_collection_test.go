package service

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"testing"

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
