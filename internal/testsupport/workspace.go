package testsupport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/openmailx/openmailx/internal/model"
	"github.com/openmailx/openmailx/internal/security"
	"github.com/openmailx/openmailx/internal/store"
)

// SeedWorkspace creates two connected IMAP accounts with deterministic mail
// data. It replaces the removed local demo workspace as the fixture used by
// integration tests.
func SeedWorkspace(t *testing.T, database *store.Store, principal model.Principal, now time.Time) (model.Account, model.Account) {
	t.Helper()
	work := CreateAccount(t, database, principal, "imap", "Aster Studio", "hello@aster.studio", "#2264d8")
	personal := CreateAccount(t, database, principal, "imap", "Personal", "lin@openmailx.local", "#d65a31")
	SeedMail(t, database, work, personal, now)
	return work, personal
}

// CreateAccount inserts a connected mailbox account with standard folders,
// calendars, address books, and task lists without contacting a mail server.
func CreateAccount(
	t *testing.T,
	database *store.Store,
	principal model.Principal,
	provider, name, email, accent string,
) model.Account {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC()
	id, err := security.NewID("acct")
	if err != nil {
		t.Fatalf("create test account id: %v", err)
	}
	if accent == "" {
		accent = "#2864dc"
	}
	account := model.Account{
		ID: id, Provider: provider, Name: name, Email: email, Status: "connected", Accent: accent,
		Capabilities: []string{"mail", "calendar", "contacts", "tasks"},
		CreatedAt:    now, UpdatedAt: now,
	}
	tx, err := database.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("starting test account transaction: %v", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO accounts(id, owner_user_id, provider, name, email, status, accent, capabilities, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		account.ID, ownerID(principal), account.Provider, account.Name, account.Email, account.Status,
		account.Accent, encodeJSON(account.Capabilities), formatTime(now), formatTime(now)); err != nil {
		t.Fatalf("creating test account: %v", err)
	}
	if err := createStandardAccountData(ctx, tx, account, now); err != nil {
		t.Fatalf("creating test account data: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatalf("committing test account: %v", err)
	}
	return account
}

type fixtureThread struct {
	folder      string
	subject     string
	fromName    string
	fromAddress string
	preview     string
	body        string
	age         time.Duration
	unread      bool
	flagged     bool
	attachment  string
}

// SeedMail inserts deterministic messages, threads, and attachments for the
// two fixture accounts.
func SeedMail(t *testing.T, database *store.Store, work, personal model.Account, now time.Time) {
	t.Helper()
	ctx := t.Context()
	workFolders, err := folderRoles(ctx, database, work.ID)
	if err != nil {
		t.Fatalf("load work folders: %v", err)
	}
	personalFolders, err := folderRoles(ctx, database, personal.ID)
	if err != nil {
		t.Fatalf("load personal folders: %v", err)
	}
	wf := workFolders
	pf := personalFolders
	workThreads := []fixtureThread{
		{"inbox", "The quiet launch issue is ready for review", "Maya Chen", "maya@fieldnotes.example", "I folded the feedback into the final draft. The pacing feels much clearer now.", "Hi Lin,\n\nI folded the last round of feedback into the final draft. The opening is quieter, the pricing section is easier to scan, and the whole issue now moves with a steady rhythm.\n\nCould you read the launch piece once before noon? I have left two notes where I think your recent work with the council would add useful context.\n\nMaya", 12 * time.Minute, true, true, "launch-review.pdf"},
		{"inbox", "Friday planning: accessibility pass", "Jon Bell", "jon@aster.studio", "Three small fixes before we ship the keyboard flow.", "The keyboard pass is almost there. I found three small gaps:\n\n1. Return should reopen the selected conversation.\n2. Focus should return to the search field after clearing results.\n3. The task checkbox needs a visible label in high-contrast mode.\n\nI have added test notes to the shared board.", 54 * time.Minute, true, false, ""},
		{"inbox", "Your September invoice", "Paper Supply", "billing@paper.example", "Invoice PS-2814 is attached and has been paid automatically.", "Invoice PS-2814 is attached. The payment has been recorded automatically and no further action is needed.", 3 * time.Hour, false, false, "invoice-2814.pdf"},
		{"inbox", "A note from the neighbourhood garden", "Samira Ali", "samira@gardens.example", "The autumn planting day will now start at nine.", "The autumn planting day will now begin at nine on Saturday. We will have tools, warm drinks, and a short orientation for anyone joining for the first time.", 21 * time.Hour, false, false, ""},
		{"inbox", "Re: Can we move Thursday?", "Theo Grant", "theo@northlight.example", "Thursday at two works for everyone.", "Thursday at two works for everyone. I have updated the invite and reserved the smaller room by the courtyard.", 27 * time.Hour, false, false, ""},
		{"archive", "August research digest", "Field Notes", "digest@fieldnotes.example", "Small observations about public spaces, memory, and care.", "This month we listened to the streets after dark, looked at how benches invite conversation, and collected four notes on neighbourhood memory.", 72 * time.Hour, false, false, ""},
		{"archive", "Hiring loop debrief", "Nadia Okafor", "nadia@aster.studio", "The panel is aligned and the written feedback is complete.", "The panel is aligned. The written feedback is complete, and the candidate raised excellent questions about how we make decisions together.", 5 * 24 * time.Hour, false, false, ""},
		{"sent", "Re: The quiet launch issue", work.Name, work.Email, "I will send notes before noon. The council story now has a clear ending.", "I will send notes before noon. The council story now has a clear ending and gives the issue somewhere memorable to land.", 8 * time.Minute, true, false, ""},
	}
	personalThreads := []fixtureThread{
		{"inbox", "Your train tickets for Saturday", "Railline", "tickets@rail.example", "Two tickets, platform 3, departing at 08:42.", "Your tickets are confirmed for Saturday at 08:42 from Central Station. Platform details will update if the service changes.", 38 * time.Minute, true, false, "tickets.pdf"},
		{"inbox", "A postcard from Lisbon", "Nora", "nora@postcards.example", "The city is all yellow light and steep streets. I found a bookshop with a cat.", "The city is all yellow light and steep streets. I found a bookshop with a cat who guards the poetry shelf and does not appear to approve of modernism.", 2 * 24 * time.Hour, false, true, ""},
		{"inbox", "Dinner on Sunday?", "Mum", "mum@family.example", "Let me know before Friday so I know how much soup to make.", "Let me know before Friday so I know how much soup to make. Bring the photographs if you remember.", 4 * 24 * time.Hour, false, false, ""},
	}
	for i, item := range workThreads {
		if err := insertThread(ctx, database, work, wf[item.folder], item, now, i); err != nil {
			t.Fatalf("insert work thread: %v", err)
		}
	}
	for i, item := range personalThreads {
		if err := insertThread(ctx, database, personal, pf[item.folder], item, now, i+20); err != nil {
			t.Fatalf("insert personal thread: %v", err)
		}
	}
}

func insertThread(ctx context.Context, database *store.Store, account model.Account, folderID string, item fixtureThread, now time.Time, index int) error {
	at := now.Add(-item.age)
	atText := formatTime(at)
	threadID := fmt.Sprintf("thr_demo_%d", index+1)
	messageID := fmt.Sprintf("msg_demo_%d", index+1)
	attachmentID := fmt.Sprintf("att_demo_%d", index+1)
	var legacyOwner string
	if err := database.DB().QueryRowContext(ctx, `SELECT COALESCE((
		SELECT account_id FROM threads WHERE id = ?
	), '')`, threadID).Scan(&legacyOwner); err != nil {
		return err
	}
	if legacyOwner != "" && legacyOwner != account.ID {
		threadID = fmt.Sprintf("thr_%s_demo_%d", account.ID, index+1)
		messageID = fmt.Sprintf("msg_%s_demo_%d", account.ID, index+1)
		attachmentID = fmt.Sprintf("att_%s_demo_%d", account.ID, index+1)
	}
	from := model.Participant{Name: item.fromName, Address: item.fromAddress}
	to := model.Participant{Name: account.Name, Address: account.Email}
	var attachments []model.Attachment
	var attachmentContent []byte
	if item.attachment != "" {
		attachmentContent = fixturePDFAttachment(item.attachment, item.subject)
		attachments = append(attachments, model.Attachment{
			ID: attachmentID, Filename: item.attachment,
			MimeType: "application/pdf", Size: int64(len(attachmentContent)),
		})
	}
	tx, err := database.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO threads(id, account_id, folder_id, subject, participants, preview, is_read, is_flagged, has_attachments, message_count, unread_count, content_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`, threadID, account.ID, folderID, item.subject, encodeJSON([]model.Participant{from, to}), item.preview, boolInt(!item.unread), boolInt(item.flagged), boolInt(len(attachments) > 0), boolInt(item.unread), atText, atText); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO messages(id, thread_id, account_id, folder_id, from_json, to_json, cc_json, subject, preview, body, received_at, content_at, is_read, is_flagged, is_draft, attachments)
		VALUES (?, ?, ?, ?, ?, ?, '[]', ?, ?, ?, ?, ?, ?, ?, 0, ?)`, messageID, threadID, account.ID, folderID, encodeJSON(from), encodeJSON([]model.Participant{to}), item.subject, item.preview, item.body, atText, atText, boolInt(!item.unread), boolInt(item.flagged), encodeJSON(attachments)); err != nil {
		return err
	}
	if attachmentContent != nil {
		sum := sha256.Sum256(attachmentContent)
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO mail_attachments(
			id, message_id, account_id, filename, mime_type, content_id, size, sha256, content, created_at
		) VALUES (?, ?, ?, ?, 'application/pdf', '', ?, ?, ?, ?)`,
			attachments[0].ID, messageID, account.ID, attachments[0].Filename,
			len(attachmentContent), fmt.Sprintf("%x", sum), attachmentContent, atText); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func fixturePDFAttachment(filename, subject string) []byte {
	text := pdfLiteral(filename + " - " + subject)
	stream := fmt.Sprintf("BT\n/F1 18 Tf\n72 740 Td\n(%s) Tj\n/F1 11 Tf\n0 -28 Td\n(OpenMailX deterministic demo attachment) Tj\nET\n", text)
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream),
	}
	var document bytes.Buffer
	document.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for index, object := range objects {
		offsets[index] = document.Len()
		fmt.Fprintf(&document, "%d 0 obj\n%s\nendobj\n", index+1, object)
	}
	xrefOffset := document.Len()
	fmt.Fprintf(&document, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, offset := range offsets {
		fmt.Fprintf(&document, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&document, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xrefOffset)
	return document.Bytes()
}

func pdfLiteral(value string) string {
	value = strings.Map(func(character rune) rune {
		if character == '\n' || character == '\r' {
			return ' '
		}
		if character < 32 || character > 126 {
			return -1
		}
		return character
	}, value)
	replacer := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`)
	return replacer.Replace(value)
}

func ownerID(principal model.Principal) string {
	if principal.OwnerID != "" {
		return principal.OwnerID
	}
	if principal.Kind == "user" {
		return principal.ID
	}
	return ""
}

func encodeJSON(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func formatTime(value time.Time) string {
	return value.UTC().Format(time.RFC3339Nano)
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func folderRoles(ctx context.Context, database *store.Store, accountID string) (map[string]string, error) {
	rows, err := database.DB().QueryContext(ctx, "SELECT id, role FROM folders WHERE account_id = ?", accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var id, role string
		if err := rows.Scan(&id, &role); err != nil {
			return nil, err
		}
		result[role] = id
	}
	return result, rows.Err()
}

func createStandardAccountData(ctx context.Context, tx *sql.Tx, account model.Account, now time.Time) error {
	standardFolders := []struct{ name, role string }{
		{"Inbox", "inbox"}, {"Sent", "sent"}, {"Drafts", "drafts"},
		{"Archive", "archive"}, {"Junk", "junk"}, {"Trash", "trash"},
	}
	for _, folder := range standardFolders {
		folderID, err := security.NewID("fld")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO folders(id, account_id, name, role) VALUES (?, ?, ?, ?)`,
			folderID, account.ID, folder.name, folder.role); err != nil {
			return fmt.Errorf("creating folder: %w", err)
		}
	}
	for table, prefix := range map[string]string{"calendars": "cal", "address_books": "book", "task_lists": "list"} {
		itemID, err := security.NewID(prefix)
		if err != nil {
			return err
		}
		var query string
		switch table {
		case "calendars":
			query = "INSERT INTO calendars(id, account_id, name, color, is_primary) VALUES (?, ?, ?, '#2563d9', 1)"
		case "address_books":
			query = "INSERT INTO address_books(id, account_id, name) VALUES (?, ?, ?)"
		default:
			query = "INSERT INTO task_lists(id, account_id, name) VALUES (?, ?, ?)"
		}
		if _, err := tx.ExecContext(ctx, query, itemID, account.ID, account.Name); err != nil {
			return fmt.Errorf("creating %s: %w", table, err)
		}
	}
	_ = now
	return nil
}
