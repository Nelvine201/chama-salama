package main

import (
	"bytes"
	"context"
	"database/sql"
	"html/template"
	"os"
	"testing"

	"chama-salama/internal/multisig"
	_ "modernc.org/sqlite"
)

func setupMigratedTestDB(t *testing.T) *sql.DB {
	t.Helper()

	db, err := sql.Open("sqlite", ":memory:?_pragma=foreign_keys=on")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })

	schema, err := os.ReadFile("schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrateDatabase(db, string(schema)); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}
	return db
}

func TestTemplatesExecuteWithoutMissingFieldErrors(t *testing.T) {
	cases := []struct {
		file string
		data any
	}{
		{
			file: "register.html",
			data: struct{ Next, Message string }{Next: "/dashboard", Message: "Test error"},
		},
		{
			file: "login.html",
			data: struct {
				Next          string
				Authenticated bool
				Message       string
			}{Next: "/dashboard", Authenticated: false, Message: "Invalid credentials"},
		},
		{
			file: "contribute.html",
			data: struct {
				ChamaID int64
				Amount  float64
				Phone   string
				Message string
			}{ChamaID: 1, Amount: 1000, Phone: "254712345678", Message: "Check your phone"},
		},
		{
			file: "withdraw-request.html",
			data: struct {
				ChamaID int64
				Message string
			}{ChamaID: 1, Message: "Invalid amount"},
		},
		{
			file: "chama-roster.html",
			data: struct {
				ChamaID         int64
				ChamaName       string
				LifecycleStatus string
				IsForming       bool
				Roster          []RosterMember
				IsAdmin         bool
				CanActivate     bool
				ActivationNote  string
				Message         string
			}{
				ChamaID:         1,
				ChamaName:       "Umoja",
				LifecycleStatus: "forming",
				IsForming:       true,
				Roster:          []RosterMember{{MemberID: 1, Name: "Alice", Role: "admin"}},
				IsAdmin:         true,
				CanActivate:     false,
				ActivationNote:  "at least two active members are required",
				Message:         "",
			},
		},
		{
			file: "dashboard.html",
			data: struct {
				FirstName           string
				ActiveChamaID       int64
				ActiveChamaName     string
				ActiveChamaStatus   string
				ActiveRole          string
				Chamas              []ChamaMembership
				Balance             float64
				Amount              float64
				Frequency           string
				Contributions       []ContributionWithMember
				RecipientName       string
				QueuePosition       int
				PersonalPaid        bool
				IsAdmin             bool
				IsAdminOrTreasurer  bool
				CanActivate         bool
				ActivationNote      string
				Cycle               *CycleSummary
				UserCycle           *UserCycleSummary
				PendingRequests     []JoinRequest
				UnreadNotifications int
				Notifications       []Notification
			}{
				FirstName:         "Alice",
				ActiveChamaID:     1,
				ActiveChamaName:   "Forming Chama",
				ActiveChamaStatus: "forming",
				ActiveRole:        "admin",
				Chamas:            []ChamaMembership{{ChamaID: 1, ChamaName: "Forming Chama", Role: "admin", LifecycleStatus: "forming"}},
				IsAdmin:           true,
				IsAdminOrTreasurer: true,
				ActivationNote:    "at least two active members are required",
				Cycle:             &CycleSummary{TargetAmount: 1000},
				UserCycle:         &UserCycleSummary{QueuePosition: 1, TotalActive: 1, ExpectedLumpSum: 1000},
			},
		},
		{
			file: "rules.html",
			data: struct {
				ChamaID         int64
				ChamaName       string
				Rules           RuleData
				IsAdmin         bool
				LifecycleStatus string
				Saved           bool
				ErrorMessage    string
			}{
				ChamaID:         1,
				ChamaName:       "Umoja",
				Rules:           RuleData{Amount: 1000, Frequency: "weekly", PenaltyType: "none", ApprovalThreshold: 1, PayoutMethod: "fixed_rotation"},
				IsAdmin:         true,
				LifecycleStatus: "active",
				Saved:           true,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			tmpl, err := template.ParseFiles(tc.file)
			if err != nil {
				t.Fatalf("parse %s: %v", tc.file, err)
			}
			var buf bytes.Buffer
			if err := tmpl.Execute(&buf, tc.data); err != nil {
				t.Fatalf("execute %s: %v", tc.file, err)
			}
		})
	}
}

func TestChamaLifecycleRotationBalanceAndSettings(t *testing.T) {
	db := setupMigratedTestDB(t)

	aliceID, err := CreateMember(db, "Alice Admin", "0711111111", "alice@example.com", "password123", "member", true)
	if err != nil {
		t.Fatal(err)
	}
	bobID, err := CreateMember(db, "Bob Treasurer", "0722222222", "bob@example.com", "password123", "member", true)
	if err != nil {
		t.Fatal(err)
	}
	carolID, err := CreateMember(db, "Carol Member", "0733333333", "carol@example.com", "password123", "member", true)
	if err != nil {
		t.Fatal(err)
	}

	chamaID, err := CreateChamaWithSettings(db, ChamaConfig{
		Name:                 "Test Chama",
		Description:          "Weekly savings",
		StartDate:            "2026-12-11",
		MaxParticipants:      5,
		ContributionAmount:   1000,
		Frequency:            "biweekly",
		NumberOfRounds:       2,
		PayoutMethod:         "fixed_rotation",
		LatePenaltyType:      "none",
		ApprovalThreshold:    1,
		WelfareReserveAmount: 0,
	}, aliceID)
	if err != nil {
		t.Fatal(err)
	}

	otherChamaID, err := CreateChamaWithSettings(db, ChamaConfig{
		Name:               "Other Chama",
		MaxParticipants:    5,
		ContributionAmount: 500,
		Frequency:          "monthly",
		NumberOfRounds:     3,
		PayoutMethod:       "fixed_rotation",
		LatePenaltyType:    "none",
		ApprovalThreshold:  1,
	}, aliceID)
	if err != nil {
		t.Fatal(err)
	}

	if err := InviteMember(db, chamaID, "0722222222", "treasurer"); err != nil {
		t.Fatal(err)
	}
	if err := RespondToInvitation(db, chamaID, bobID, true); err != nil {
		t.Fatal(err)
	}

	if err := ActivateChama(db, chamaID); err != nil {
		t.Fatalf("activate chama: %v", err)
	}

	// Verify 1-based queue positions for Alice (#1) and Bob (#2) and biweekly payout date spacing.
	aliceSummary, err := GetUserCycleSummary(db, chamaID, aliceID)
	if err != nil {
		t.Fatal(err)
	}
	bobSummary, err := GetUserCycleSummary(db, chamaID, bobID)
	if err != nil {
		t.Fatal(err)
	}
	if aliceSummary.QueuePosition != 1 || bobSummary.QueuePosition != 2 {
		t.Fatalf("unexpected queue positions: alice=%d bob=%d (want 1 and 2)", aliceSummary.QueuePosition, bobSummary.QueuePosition)
	}
	if aliceSummary.ExpectedPayoutDate == bobSummary.ExpectedPayoutDate {
		t.Fatalf("expected different payout dates for round 1 vs round 2, both got %s", aliceSummary.ExpectedPayoutDate)
	}

	// Fund round 1 for both active members.
	cycleID, _, _, err := GetOrCreateCurrentCycle(db, chamaID)
	if err != nil {
		t.Fatal(err)
	}
	for i, memberInfo := range []struct {
		id    int64
		phone string
		cid   string
		rcpt  string
	}{
		{aliceID, "0711111111", "ws_CO_1", "RCPT1"},
		{bobID, "0722222222", "ws_CO_2", "RCPT2"},
	} {
		contribID, err := CreatePendingSTKContribution(db, memberInfo.id, chamaID, cycleID, 1000, memberInfo.phone)
		if err != nil {
			t.Fatalf("create pending %d: %v", i, err)
		}
		if err := AttachSTKCheckoutRequestID(db, contribID, memberInfo.cid); err != nil {
			t.Fatalf("attach %d: %v", i, err)
		}
		if err := ConfirmSTKContribution(db, memberInfo.cid, true, 1000, memberInfo.phone, memberInfo.rcpt); err != nil {
			t.Fatalf("confirm %d: %v", i, err)
		}
	}

	// Withdrawal requested by Carol/Alice and signed by Admin + Treasurer reduces balance.
	if _, err := db.Exec("INSERT INTO chama_members (chama_id, member_id, role, status) VALUES (?, ?, 'member', 'active')", chamaID, carolID); err != nil {
		t.Fatal(err)
	}
	wID, err := CreateWithdrawal(db, carolID, chamaID, 500, "Emergency")
	if err != nil {
		t.Fatal(err)
	}
	ms := multisig.NewService(db)
	if err := ms.RecordApproval(context.Background(), wID, aliceID, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := ms.RecordApproval(context.Background(), wID, bobID, "treasurer"); err != nil {
		t.Fatal(err)
	}

	bal, err := GetGroupBalanceForChama(db, chamaID)
	if err != nil {
		t.Fatal(err)
	}
	if bal != 1500 {
		t.Fatalf("balance = %.2f; want 1500.00 (2000 collected - 500 disbursed)", bal)
	}

	// Complete round 1 (advances to round 2 because Carol must also fund round 1 first; fund Carol too).
	contribID, err := CreatePendingSTKContribution(db, carolID, chamaID, cycleID, 1000, "0733333333")
	if err != nil {
		t.Fatal(err)
	}
	if err := AttachSTKCheckoutRequestID(db, contribID, "ws_CO_3"); err != nil {
		t.Fatal(err)
	}
	if err := ConfirmSTKContribution(db, "ws_CO_3", true, 1000, "0733333333", "RCPT3"); err != nil {
		t.Fatal(err)
	}

	if err := CompleteCurrentCycle(db, chamaID); err != nil {
		t.Fatalf("complete round 1: %v", err)
	}
	_, round2Num, _, err := GetOrCreateCurrentCycle(db, chamaID)
	if err != nil || round2Num != 2 {
		t.Fatalf("expected round 2, got %d (err=%v)", round2Num, err)
	}

	// Scoped settings update on chamaID must not overwrite otherChamaID.
	if err := SetGroupSettingsForChama(db, chamaID, GroupSettings{
		ContributionAmount: 1500,
		Frequency:          "monthly",
		LatePenaltyType:    "none",
	}); err != nil {
		t.Fatal(err)
	}
	otherSettings, err := GetGroupSettingsByChama(db, otherChamaID)
	if err != nil {
		t.Fatal(err)
	}
	if otherSettings.ContributionAmount != 500 {
		t.Fatalf("other chama settings mutated: got %.2f; want 500", otherSettings.ContributionAmount)
	}

	// CloseChama marks lifecycle_status closed.
	if err := CloseChama(db, otherChamaID); err != nil {
		t.Fatal(err)
	}
	status, err := GetChamaLifecycleStatus(db, otherChamaID)
	if err != nil || status != "closed" {
		t.Fatalf("closed status = %q (err=%v); want closed", status, err)
	}

	// MarkNotificationsRead clears unread notifications.
	if err := CreateNotification(db, aliceID, "Test", "Unread", "system"); err != nil {
		t.Fatal(err)
	}
	if err := MarkNotificationsRead(db, aliceID); err != nil {
		t.Fatal(err)
	}
	var unread int
	if err := db.QueryRow("SELECT COUNT(*) FROM notifications WHERE member_id = ? AND read_at IS NULL", aliceID).Scan(&unread); err != nil {
		t.Fatal(err)
	}
	if unread != 0 {
		t.Fatalf("unread notifications = %d; want 0", unread)
	}
}
