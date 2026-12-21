package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	"github.com/openmailx/openmailx/internal/apperrors"
	"github.com/openmailx/openmailx/internal/model"
)

func (s *Service) SeedDemo(ctx context.Context) error {
	var adminID string
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COALESCE((
		SELECT id FROM users WHERE role = 'admin' ORDER BY created_at, id LIMIT 1
	), '')`).Scan(&adminID); err != nil {
		return fmt.Errorf("finding demo workspace owner: %w", err)
	}
	if adminID == "" {
		return s.seedDemo(ctx, s.UserPrincipal())
	}
	return s.seedDemo(ctx, model.Principal{
		Kind: "user", ID: adminID, OwnerID: adminID, Role: model.RoleAdmin, Now: s.clock,
	})
}

func (s *Service) SeedDemoFor(ctx context.Context, principal model.Principal) error {
	if principal.Kind != "user" {
		return apperrors.ErrForbidden
	}
	return s.seedDemo(ctx, principal)
}

func (s *Service) seedDemo(ctx context.Context, principal model.Principal) error {
	existing, err := s.ListAccounts(ctx, principal)
	if err != nil {
		return err
	}
	var work, personal model.Account
	for _, account := range existing {
		if account.Provider != "local" {
			continue
		}
		switch {
		case work.ID == "" && (strings.EqualFold(account.Email, "hello@aster.studio") || strings.EqualFold(account.Name, "Aster Studio")):
			work = account
		case personal.ID == "" && (strings.EqualFold(account.Email, "lin@openmailx.local") || strings.EqualFold(account.Name, "Personal")):
			personal = account
		}
	}
	if len(existing) > 0 && work.ID == "" && personal.ID == "" {
		return nil
	}
	if work.ID == "" {
		work, err = s.CreateAccount(ctx, principal, model.Account{
			Provider: "local", Name: "Aster Studio", Email: "hello@aster.studio", Accent: "#2264d8",
			Capabilities: []string{"mail", "calendar", "contacts", "tasks"},
		})
		if err != nil {
			return err
		}
	}
	if personal.ID == "" {
		personal, err = s.CreateAccount(ctx, principal, model.Account{
			Provider: "local", Name: "Personal", Email: "lin@openmailx.local", Accent: "#d65a31",
			Capabilities: []string{"mail", "calendar", "contacts", "tasks"},
		})
		if err != nil {
			return err
		}
	}
	if err := s.seedMail(ctx, principal, work, personal); err != nil {
		return err
	}
	if err := s.seedCalendar(ctx, principal, work, personal); err != nil {
		return err
	}
	if err := s.seedContactsAndTasks(ctx, principal, work, personal); err != nil {
		return err
	}
	s.publish(principal, "workspace.seeded", map[string]any{"accounts": 2})
	return nil
}

type demoThread struct {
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

func (s *Service) seedMail(ctx context.Context, principal model.Principal, work, personal model.Account) error {
	now := s.clock()
	workFolders, err := s.ListFolders(ctx, principal, work.ID)
	if err != nil {
		return err
	}
	personalFolders, err := s.ListFolders(ctx, principal, personal.ID)
	if err != nil {
		return err
	}
	folderByRole := func(folders []model.Folder) map[string]string {
		result := make(map[string]string, len(folders))
		for _, folder := range folders {
			result[folder.Role] = folder.ID
		}
		return result
	}
	wf := folderByRole(workFolders)
	pf := folderByRole(personalFolders)
	workThreads := []demoThread{
		{"inbox", "The quiet launch issue is ready for review", "Maya Chen", "maya@fieldnotes.example", "I folded the feedback into the final draft. The pacing feels much clearer now.", "Hi Lin,\n\nI folded the last round of feedback into the final draft. The opening is quieter, the pricing section is easier to scan, and the whole issue now moves with a steady rhythm.\n\nCould you read the launch piece once before noon? I have left two notes where I think your recent work with the council would add useful context.\n\nMaya", 12 * time.Minute, true, true, "launch-review.pdf"},
		{"inbox", "Friday planning: accessibility pass", "Jon Bell", "jon@aster.studio", "Three small fixes before we ship the keyboard flow.", "The keyboard pass is almost there. I found three small gaps:\n\n1. Return should reopen the selected conversation.\n2. Focus should return to the search field after clearing results.\n3. The task checkbox needs a visible label in high-contrast mode.\n\nI have added test notes to the shared board.", 54 * time.Minute, true, false, ""},
		{"inbox", "Your September invoice", "Paper Supply", "billing@paper.example", "Invoice PS-2814 is attached and has been paid automatically.", "Invoice PS-2814 is attached. The payment has been recorded automatically and no further action is needed.", 3 * time.Hour, false, false, "invoice-2814.pdf"},
		{"inbox", "A note from the neighbourhood garden", "Samira Ali", "samira@gardens.example", "The autumn planting day will now start at nine.", "The autumn planting day will now begin at nine on Saturday. We will have tools, warm drinks, and a short orientation for anyone joining for the first time.", 21 * time.Hour, false, false, ""},
		{"inbox", "Re: Can we move Thursday?", "Theo Grant", "theo@northlight.example", "Thursday at two works for everyone.", "Thursday at two works for everyone. I have updated the invite and reserved the smaller room by the courtyard.", 27 * time.Hour, false, false, ""},
		{"archive", "August research digest", "Field Notes", "digest@fieldnotes.example", "Small observations about public spaces, memory, and care.", "This month we listened to the streets after dark, looked at how benches invite conversation, and collected four notes on neighbourhood memory.", 72 * time.Hour, false, false, ""},
		{"archive", "Hiring loop debrief", "Nadia Okafor", "nadia@aster.studio", "The panel is aligned and the written feedback is complete.", "The panel is aligned. The written feedback is complete, and the candidate raised excellent questions about how we make decisions together.", 5 * 24 * time.Hour, false, false, ""},
		{"sent", "Re: The quiet launch issue", work.Name, work.Email, "I will send notes before noon. The council story now has a clear ending.", "I will send notes before noon. The council story now has a clear ending and gives the issue somewhere memorable to land.", 8 * time.Minute, true, false, ""},
	}
	personalThreads := []demoThread{
		{"inbox", "Your train tickets for Saturday", "Railline", "tickets@rail.example", "Two tickets, platform 3, departing at 08:42.", "Your tickets are confirmed for Saturday at 08:42 from Central Station. Platform details will update if the service changes.", 38 * time.Minute, true, false, "tickets.pdf"},
		{"inbox", "A postcard from Lisbon", "Nora", "nora@postcards.example", "The city is all yellow light and steep streets. I found a bookshop with a cat.", "The city is all yellow light and steep streets. I found a bookshop with a cat who guards the poetry shelf and does not appear to approve of modernism.", 2 * 24 * time.Hour, false, true, ""},
		{"inbox", "Dinner on Sunday?", "Mum", "mum@family.example", "Let me know before Friday so I know how much soup to make.", "Let me know before Friday so I know how much soup to make. Bring the photographs if you remember.", 4 * 24 * time.Hour, false, false, ""},
	}
	for i, item := range workThreads {
		if err := s.insertDemoThread(ctx, work, wf[item.folder], item, now, i); err != nil {
			return err
		}
	}
	for i, item := range personalThreads {
		if err := s.insertDemoThread(ctx, personal, pf[item.folder], item, now, i+20); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) insertDemoThread(ctx context.Context, account model.Account, folderID string, item demoThread, now time.Time, index int) error {
	at := now.Add(-item.age)
	atText := formatTime(at)
	threadID := fmt.Sprintf("thr_demo_%d", index+1)
	messageID := fmt.Sprintf("msg_demo_%d", index+1)
	attachmentID := fmt.Sprintf("att_demo_%d", index+1)
	var legacyOwner string
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COALESCE((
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
		attachmentContent = demoPDFAttachment(item.attachment, item.subject)
		attachments = append(attachments, model.Attachment{
			ID: attachmentID, Filename: item.attachment,
			MimeType: "application/pdf", Size: int64(len(attachmentContent)),
		})
	}
	tx, err := s.store.DB().BeginTx(ctx, nil)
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

func demoPDFAttachment(filename, subject string) []byte {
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

func (s *Service) seedCalendar(ctx context.Context, principal model.Principal, work, personal model.Account) error {
	calendars, err := s.ListCalendars(ctx, principal)
	if err != nil {
		return err
	}
	byAccount := make(map[string]string)
	for _, calendar := range calendars {
		byAccount[calendar.AccountID] = calendar.ID
	}
	today := s.clock().Truncate(24 * time.Hour).Add(12 * time.Hour)
	events := []model.Event{
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Launch review", StartsAt: today.Add(2 * time.Hour), EndsAt: today.Add(3 * time.Hour), Location: "Studio · Courtyard room"},
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Accessibility pass", StartsAt: today.Add(26 * time.Hour), EndsAt: today.Add(27*time.Hour + 30*time.Minute), Location: "Focus room"},
		{CalendarID: byAccount[work.ID], AccountID: work.ID, Title: "Garden planting", StartsAt: today.Add(72*time.Hour + 9*time.Hour), EndsAt: today.Add(72*time.Hour + 11*time.Hour), Location: "Community garden"},
		{CalendarID: byAccount[personal.ID], AccountID: personal.ID, Title: "Train to the coast", StartsAt: today.Add(96 * time.Hour), EndsAt: today.Add(96*time.Hour + 5*time.Hour), Location: "Central Station"},
		{CalendarID: byAccount[personal.ID], AccountID: personal.ID, Title: "Dinner with Mum", StartsAt: today.Add(120 * time.Hour), EndsAt: today.Add(120*time.Hour + 2*time.Hour), Location: "Home"},
	}
	for _, event := range events {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM events WHERE account_id = ? AND title = ?", event.AccountID, event.Title).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateEvent(ctx, principal, CreateEventInput{CalendarID: event.CalendarID, Title: event.Title, Location: event.Location, StartsAt: event.StartsAt, EndsAt: event.EndsAt}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) seedContactsAndTasks(ctx context.Context, principal model.Principal, work, personal model.Account) error {
	var workBook, personalBook, workList, personalList string
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM address_books WHERE account_id = ?", work.ID).Scan(&workBook); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM address_books WHERE account_id = ?", personal.ID).Scan(&personalBook); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM task_lists WHERE account_id = ?", work.ID).Scan(&workList); err != nil {
		return err
	}
	if err := s.store.DB().QueryRowContext(ctx, "SELECT id FROM task_lists WHERE account_id = ?", personal.ID).Scan(&personalList); err != nil {
		return err
	}
	contacts := []CreateContactInput{
		{AddressBookID: workBook, Name: "Maya Chen", Email: "maya@fieldnotes.example", Company: "Field Notes", Tags: []string{"Editorial"}},
		{AddressBookID: workBook, Name: "Jon Bell", Email: "jon@aster.studio", Company: "Aster Studio", Tags: []string{"Design"}},
		{AddressBookID: workBook, Name: "Nadia Okafor", Email: "nadia@aster.studio", Company: "Aster Studio", Tags: []string{"Studio"}},
		{AddressBookID: personalBook, Name: "Nora", Email: "nora@postcards.example", Tags: []string{"Friends"}},
		{AddressBookID: personalBook, Name: "Mum", Email: "mum@family.example", Tags: []string{"Family"}},
	}
	for _, contact := range contacts {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM contacts WHERE account_id = (SELECT account_id FROM address_books WHERE id = ?) AND email = ?", contact.AddressBookID, contact.Email).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateContact(ctx, principal, contact); err != nil {
			return err
		}
	}
	due := s.clock().Add(24 * time.Hour)
	tasks := []CreateTaskInput{
		{TaskListID: workList, Title: "Send launch notes to Maya", Notes: "Add the council paragraph and keep the ending quiet.", DueAt: &due},
		{TaskListID: workList, Title: "Review keyboard focus after clearing search"},
		{TaskListID: workList, Title: "Book the courtyard room for Thursday", DueAt: &due},
		{TaskListID: personalList, Title: "Pack the books for Lisbon"},
		{TaskListID: personalList, Title: "Confirm Sunday dinner"},
	}
	for _, task := range tasks {
		var count int
		if err := s.store.DB().QueryRowContext(ctx, "SELECT COUNT(*) FROM tasks WHERE account_id = (SELECT account_id FROM task_lists WHERE id = ?) AND title = ?", task.TaskListID, task.Title).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			continue
		}
		if _, err := s.CreateTask(ctx, principal, task); err != nil {
			return err
		}
	}
	return nil
}
