package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type Chama struct {
	ID        int64
	Name      string
	CreatedBy int64
}

func CreateChama(db *sql.DB, name string, createdBy int64) (int64, error) {
	if name == "" {
		return 0, fmt.Errorf("chama name is required")
	}
	result, err := db.Exec(
		"INSERT INTO chamas (name, created_by, lifecycle_status) VALUES (?, ?, 'forming')",
		name, createdBy,
	)
	if err != nil {
		return 0, err
	}

	chamaID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}

	_, err = db.Exec(
		"INSERT INTO chama_members (chama_id, member_id, role) VALUES (?, ?, ?)",
		chamaID, createdBy, "admin",
	)
	if err != nil {
		return 0, err
	}

	return chamaID, nil
}

type ChamaConfig struct {
	Name                  string
	Description           string
	StartDate             string
	MaxParticipants       int
	ContributionAmount    float64
	Frequency             string
	NumberOfRounds        int
	PayoutMethod          string
	GracePeriodDays       int
	LatePenaltyType       string
	LatePenaltyAmount     float64
	WelfareReserveAmount  float64
	ApprovalThreshold     int
	PayoutDestinationType string
	PaybillNumber         string
	TillNumber            string
	TreasurerPhone        string
	TreasurerAccountName  string
}

func CreateChamaWithSettings(db *sql.DB, config ChamaConfig, createdBy int64) (int64, error) {
	if config.Name == "" {
		return 0, fmt.Errorf("chama name is required")
	}

	if config.MaxParticipants < 2 {
		return 0, fmt.Errorf("maximum participants must be at least 2")
	}

	if config.ContributionAmount <= 0 {
		return 0, fmt.Errorf("contribution amount must be greater than zero")
	}

	if config.NumberOfRounds <= 0 {
		return 0, fmt.Errorf("number of rounds must be greater than zero")
	}

	if config.Frequency != "weekly" &&
		config.Frequency != "biweekly" &&
		config.Frequency != "monthly" {
		return 0, fmt.Errorf("invalid contribution frequency")
	}
	if config.PayoutMethod != "fixed_rotation" {
		return 0, fmt.Errorf("only fixed rotation payout is supported")
	}

	if config.GracePeriodDays < 0 {
		return 0, fmt.Errorf("grace period cannot be negative")
	}

	if config.ApprovalThreshold < 1 {
		return 0, fmt.Errorf("approval threshold must be at least 1")
	}

	if config.LatePenaltyType != "none" &&
		config.LatePenaltyType != "fixed" &&
		config.LatePenaltyType != "percentage" {
		return 0, fmt.Errorf("invalid late penalty type")
	}

	if config.LatePenaltyType == "percentage" &&
		(config.LatePenaltyAmount <= 0 || config.LatePenaltyAmount > 100) {
		return 0, fmt.Errorf("late penalty percentage must be between 0 and 100")
	}

	if config.LatePenaltyType == "fixed" &&
		config.LatePenaltyAmount <= 0 {
		return 0, fmt.Errorf("fixed late penalty must be greater than zero")
	}

	if config.WelfareReserveAmount < 0 {
		return 0, fmt.Errorf("welfare reserve cannot be negative")
	}

	if config.WelfareReserveAmount >= config.ContributionAmount {
		return 0, fmt.Errorf("welfare reserve must be less than contribution amount")
	}

	tx, err := db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	result, err := tx.Exec(
		`INSERT INTO chamas
        (name, description, start_date, max_participants, created_by, lifecycle_status)
     VALUES (?, ?, ?, ?, ?, 'forming')`,
		config.Name,
		config.Description,
		config.StartDate,
		config.MaxParticipants,
		createdBy,
	)
	if err != nil {
		return 0, err
	}

	chamaID, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(
		`INSERT INTO group_settings (
			chama_id,
			contribution_amount,
			frequency,
			number_of_rounds,
			payout_method,
			grace_period_days,
			late_penalty_type,
			late_penalty_amount,
			welfare_reserve_amount,
			approval_threshold,
			payout_destination_type,
			paybill_number,
			till_number,
			treasurer_phone,
			treasurer_account_name
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		chamaID,
		config.ContributionAmount,
		config.Frequency,
		config.NumberOfRounds,
		config.PayoutMethod,
		config.GracePeriodDays,
		config.LatePenaltyType,
		config.LatePenaltyAmount,
		config.WelfareReserveAmount,
		config.ApprovalThreshold,
		config.PayoutDestinationType,
		config.PaybillNumber,
		config.TillNumber,
		config.TreasurerPhone,
		config.TreasurerAccountName,
	)
	if err != nil {
		return 0, err
	}

	_, err = tx.Exec(
		`INSERT INTO chama_members
			(chama_id, member_id, role, status)
		 VALUES (?, ?, ?, ?)`,
		chamaID,
		createdBy,
		"admin",
		"active",
	)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}

	return chamaID, nil
}

type ChamaMembership struct {
	ChamaID         int64
	ChamaName       string
	Role            string
	LifecycleStatus string
	MaxParticipants int
}

func GetMemberChamas(db *sql.DB, memberID int64) ([]ChamaMembership, error) {
	rows, err := db.Query(
		`SELECT c.id, c.name, cm.role, c.lifecycle_status,
                COALESCE(c.max_participants, 0)
         FROM chama_members cm
         JOIN chamas c ON cm.chama_id = c.id
         WHERE cm.member_id = ? AND cm.status = 'active'`,
		memberID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var memberships []ChamaMembership
	for rows.Next() {
		var m ChamaMembership
		if err := rows.Scan(
			&m.ChamaID,
			&m.ChamaName,
			&m.Role,
			&m.LifecycleStatus,
			&m.MaxParticipants,
		); err != nil {
			return nil, err
		}
		memberships = append(memberships, m)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return memberships, nil
}

type chamaActivationQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
}

func validateChamaActivation(q chamaActivationQuerier, chamaID int64) error {
	var lifecycleStatus string
	var maxParticipants int

	err := q.QueryRow(`
		SELECT lifecycle_status, max_participants
		FROM chamas
		WHERE id = ?
	`, chamaID).Scan(&lifecycleStatus, &maxParticipants)
	if err != nil {
		return err
	}

	if lifecycleStatus != "forming" {
		return fmt.Errorf("only a forming Chama can be activated")
	}

	var contributionAmount float64
	var frequency string
	var payoutMethod string
	var numberOfRounds int

	err = q.QueryRow(`
		SELECT contribution_amount, frequency, payout_method, number_of_rounds
		FROM group_settings
		WHERE chama_id = ?
		LIMIT 1
	`, chamaID).Scan(
		&contributionAmount,
		&frequency,
		&payoutMethod,
		&numberOfRounds,
	)
	if err != nil {
		return fmt.Errorf("Chama settings are incomplete: %w", err)
	}

	if contributionAmount <= 0 {
		return fmt.Errorf("contribution amount must be greater than zero")
	}

	if frequency != "weekly" &&
		frequency != "biweekly" &&
		frequency != "monthly" {
		return fmt.Errorf("invalid contribution frequency")
	}

	if payoutMethod != "fixed_rotation" {
		return fmt.Errorf("Chama must use fixed rotation")
	}

	if numberOfRounds <= 0 {
		return fmt.Errorf("number of rounds must be greater than zero")
	}

	if maxParticipants < 2 {
		return fmt.Errorf("maximum participants must be at least 2")
	}

	var activeMembers int
	err = q.QueryRow(`
		SELECT COUNT(*)
		FROM chama_members
		WHERE chama_id = ? AND status = 'active'
	`, chamaID).Scan(&activeMembers)
	if err != nil {
		return err
	}

	if activeMembers < 2 {
		return fmt.Errorf("at least two active members are required")
	}

	if activeMembers > maxParticipants {
		return fmt.Errorf("active membership exceeds the maximum participants")
	}

	// All invitations must be resolved before activation.
	var pendingInvitations int
	err = q.QueryRow(`
	SELECT COUNT(*)
	FROM chama_members
	WHERE chama_id = ? AND status = 'pending'
`, chamaID).Scan(&pendingInvitations)
	if err != nil {
		return err
	}

	if pendingInvitations > 0 {
		return fmt.Errorf("all pending invitations must be resolved before activation")
	}

	// All join requests must be reviewed before activation.
	var pendingJoinRequests int
	err = q.QueryRow(`
	SELECT COUNT(*)
	FROM chama_join_requests
	WHERE chama_id = ? AND status = 'pending'
`, chamaID).Scan(&pendingJoinRequests)
	if err != nil {
		return err
	}

	if pendingJoinRequests > 0 {
		return fmt.Errorf("all pending join requests must be reviewed before activation")
	}

	return nil
}

func CanActivateChama(db *sql.DB, chamaID int64) error {
	return validateChamaActivation(db, chamaID)
}

func ActivateChama(db *sql.DB, chamaID int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := validateChamaActivation(tx, chamaID); err != nil {
		return err
	}

	result, err := tx.Exec(`
		UPDATE chamas
		SET lifecycle_status = 'active'
		WHERE id = ? AND lifecycle_status = 'forming'
	`, chamaID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected != 1 {
		return fmt.Errorf("Chama could not be activated")
	}

	return tx.Commit()
}

func GetChamaLifecycleStatus(db *sql.DB, chamaID int64) (string, error) {
	var status string
	err := db.QueryRow(
		"SELECT lifecycle_status FROM chamas WHERE id = ?",
		chamaID,
	).Scan(&status)
	return status, err
}

type RosterMember struct {
	MemberID int64
	Name     string
	Role     string
}

func GetChamaRoster(db *sql.DB, chamaID int64) ([]RosterMember, error) {
	rows, err := db.Query(
		`SELECT m.id, m.name, cm.role
		 FROM chama_members cm
		 JOIN members m ON cm.member_id = m.id
		 WHERE cm.chama_id = ? AND cm.status = 'active'`,
		chamaID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var roster []RosterMember
	for rows.Next() {
		var r RosterMember
		if err := rows.Scan(&r.MemberID, &r.Name, &r.Role); err != nil {
			return nil, err
		}
		roster = append(roster, r)
	}
	return roster, nil
}

func InviteMember(db *sql.DB, chamaID int64, identifier, role string) error {
	member, _, err := getMemberByIdentifier(db, identifier)
	if err != nil {
		return fmt.Errorf("no registered member found with that phone or email")
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var lifecycleStatus string
	var maxParticipants int
	err = tx.QueryRow(`
		SELECT lifecycle_status, COALESCE(max_participants, 0)
		FROM chamas
		WHERE id = ?
	`, chamaID).Scan(&lifecycleStatus, &maxParticipants)
	if err != nil {
		return fmt.Errorf("chama not found")
	}

	if lifecycleStatus != "forming" {
		return fmt.Errorf("this chama is no longer accepting new members")
	}

	var existing int
	err = tx.QueryRow(`
		SELECT COUNT(*)
		FROM chama_members
		WHERE chama_id = ? AND member_id = ?
	`, chamaID, member.ID).Scan(&existing)
	if err != nil {
		return err
	}
	if existing > 0 {
		return fmt.Errorf("this member already has a membership or pending invite for this chama")
	}

	var activeAndPending int
	err = tx.QueryRow(`
		SELECT COUNT(*)
		FROM chama_members
		WHERE chama_id = ? AND status IN ('active', 'pending')
	`, chamaID).Scan(&activeAndPending)
	if err != nil {
		return err
	}
	if maxParticipants > 0 && activeAndPending >= maxParticipants {
		return fmt.Errorf("this chama has no available membership slots")
	}

	_, err = tx.Exec(`
		INSERT INTO chama_members (chama_id, member_id, role, status)
		VALUES (?, ?, ?, 'pending')
	`, chamaID, member.ID, role)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func RespondToInvitation(db *sql.DB, chamaID, memberID int64, accept bool) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var lifecycleStatus string
	var maxParticipants int
	err = tx.QueryRow(`
		SELECT lifecycle_status, COALESCE(max_participants, 0)
		FROM chamas
		WHERE id = ?
	`, chamaID).Scan(&lifecycleStatus, &maxParticipants)
	if err != nil {
		return fmt.Errorf("chama not found")
	}

	if accept {
		if lifecycleStatus != "forming" {
			return fmt.Errorf("this chama is no longer accepting new members")
		}

		var activeAndPending int
		err = tx.QueryRow(`
			SELECT COUNT(*)
			FROM chama_members
			WHERE chama_id = ? AND status IN ('active', 'pending')
		`, chamaID).Scan(&activeAndPending)
		if err != nil {
			return err
		}

		if maxParticipants > 0 && activeAndPending > maxParticipants {
			return fmt.Errorf("this chama has no available membership slots")
		}
	}

	status := "declined"
	if accept {
		status = "active"
	}

	result, err := tx.Exec(`
		UPDATE chama_members
		SET status = ?
		WHERE chama_id = ? AND member_id = ? AND status = 'pending'
	`, status, chamaID, memberID)
	if err != nil {
		return err
	}

	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return fmt.Errorf("no pending invitation found")
	}

	return tx.Commit()
}

type PendingInvitation struct {
	ChamaID   int64
	ChamaName string
	Role      string
}

func GetPendingInvitations(db *sql.DB, memberID int64) (string, []PendingInvitation, error) {
	var memberName string
	db.QueryRow("SELECT name FROM members WHERE id = ?", memberID).Scan(&memberName)

	rows, err := db.Query(
		`SELECT c.id, c.name, cm.role
		 FROM chama_members cm
		 JOIN chamas c ON cm.chama_id = c.id
		 WHERE cm.member_id = ? AND cm.status = 'pending'`,
		memberID,
	)
	if err != nil {
		return memberName, nil, err
	}
	defer rows.Close()

	var invitations []PendingInvitation
	for rows.Next() {
		var i PendingInvitation
		if err := rows.Scan(&i.ChamaID, &i.ChamaName, &i.Role); err != nil {
			return memberName, nil, err
		}
		invitations = append(invitations, i)
	}
	return memberName, invitations, nil
}

func GetMemberRoleInChama(db *sql.DB, chamaID, memberID int64) (string, error) {
	var role string
	err := db.QueryRow(
		"SELECT role FROM chama_members WHERE chama_id = ? AND member_id = ? AND status = 'active'",
		chamaID, memberID,
	).Scan(&role)
	if err != nil {
		return "", err
	}
	return role, nil
}

type ChamaCard struct {
	ChamaID                 int64
	ChamaName               string
	Role                    string
	MemberCount             int
	QueuePosition           int
	NextRecipientName       string
	NextPayoutDate          string
	ContributionPaid        bool
	ContributionAmount      float64
	PendingInviteCount      int
	PendingJoinRequestCount int
	LifecycleStatus         string
	MaxParticipants         int
}

func GetMemberChamaCards(db *sql.DB, memberID int64) ([]ChamaCard, error) {
	memberships, err := GetMemberChamas(db, memberID)
	if err != nil {
		return nil, err
	}

	var cards []ChamaCard

	for _, m := range memberships {
		var c ChamaCard

		c.ChamaID = m.ChamaID
		c.ChamaName = m.ChamaName
		c.Role = m.Role
		c.LifecycleStatus = m.LifecycleStatus
		c.MaxParticipants = m.MaxParticipants

		// Count active members.
		err := db.QueryRow(
			`SELECT COUNT(*)
			 FROM chama_members
			 WHERE chama_id = ? AND status = 'active'`,
			m.ChamaID,
		).Scan(&c.MemberCount)
		if err != nil {
			return nil, err
		}

		// Load contribution settings.
		var amount float64
		var position int
		var nextDate sql.NullString

		settingsErr := db.QueryRow(
			`SELECT contribution_amount, payout_position, next_payout_date
			 FROM group_settings
			 WHERE chama_id = ?
			 LIMIT 1`,
			m.ChamaID,
		).Scan(&amount, &position, &nextDate)

		if settingsErr != nil && settingsErr != sql.ErrNoRows {
			return nil, settingsErr
		}

		c.ContributionAmount = amount

		// Payout and contribution information is only relevant
		// after the Chama becomes active.
		if strings.EqualFold(m.LifecycleStatus, "active") {
			c.NextPayoutDate = nextDate.String

			db.QueryRow(
				`SELECT name FROM members WHERE id = (
					SELECT member_id
					FROM chama_members
					WHERE chama_id = ? AND status = 'active'
					ORDER BY joined_at, id
					LIMIT 1 OFFSET ?
				)`,
				m.ChamaID, position,
			).Scan(&c.NextRecipientName)

			db.QueryRow(
				`SELECT COUNT(*) + 1
				 FROM chama_members cm
				 JOIN chama_members target ON target.chama_id = cm.chama_id AND target.member_id = ? AND target.status = 'active'
				 WHERE cm.chama_id = ? AND cm.status = 'active'
				 AND (cm.joined_at < target.joined_at OR (cm.joined_at = target.joined_at AND cm.id < target.id))`,
				memberID, m.ChamaID,
			).Scan(&c.QueuePosition)

			var paidCount int

			db.QueryRow(
				`SELECT COUNT(*)
				 FROM contributions
				 WHERE chama_id = ?
				 AND member_id = ?
				 AND status = 'synced'`,
				m.ChamaID, memberID,
			).Scan(&paidCount)

			c.ContributionPaid = paidCount > 0
		}

		// Load pending requests for administrators.
		if m.Role == "admin" {
			db.QueryRow(
				`SELECT COUNT(*)
				 FROM chama_members
				 WHERE chama_id = ? AND status = 'pending'`,
				m.ChamaID,
			).Scan(&c.PendingInviteCount)

			db.QueryRow(
				`SELECT COUNT(*)
				 FROM chama_join_requests
				 WHERE chama_id = ? AND status = 'pending'`,
				m.ChamaID,
			).Scan(&c.PendingJoinRequestCount)
		}

		cards = append(cards, c)
	}

	return cards, nil
}

func GetGroupBalanceForChama(db *sql.DB, chamaID int64) (float64, error) {
	var total float64
	err := db.QueryRow(`
		SELECT
			COALESCE((SELECT SUM(amount) FROM contributions WHERE chama_id = ? AND status = 'synced'), 0) -
			COALESCE((SELECT SUM(amount) FROM withdrawals WHERE chama_id = ? AND status IN ('DISBURSED', 'approved')), 0)
	`, chamaID, chamaID).Scan(&total)
	return total, err
}

func GetGroupSettingsForChama(db *sql.DB, chamaID int64) (float64, string, error) {
	var amount float64
	var frequency string
	err := db.QueryRow("SELECT contribution_amount, frequency FROM group_settings WHERE chama_id = ? LIMIT 1", chamaID).Scan(&amount, &frequency)
	return amount, frequency, err
}

func GetRecentContributionsForChama(db *sql.DB, chamaID int64, limit int) ([]ContributionWithMember, error) {
	rows, err := db.Query(
		`SELECT c.id, m.name, c.amount, c.paid_on, c.status
		 FROM contributions c JOIN members m ON c.member_id = m.id
		 WHERE c.chama_id = ? ORDER BY c.id DESC LIMIT ?`, chamaID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []ContributionWithMember
	for rows.Next() {
		var c ContributionWithMember
		if err := rows.Scan(&c.ID, &c.MemberName, &c.Amount, &c.PaidOn, &c.Status); err != nil {
			return nil, err
		}
		results = append(results, c)
	}
	return results, nil
}

func GetPayoutQueueInfo(db *sql.DB, chamaID, memberID int64) (recipientName string, position int, queuePos int) {
	db.QueryRow("SELECT payout_position FROM group_settings WHERE chama_id = ? LIMIT 1", chamaID).Scan(&position)
	db.QueryRow(
		`SELECT name FROM members WHERE id = (
			SELECT member_id FROM chama_members WHERE chama_id = ? AND status = 'active' ORDER BY joined_at, id LIMIT 1 OFFSET ?
		)`, chamaID, position,
	).Scan(&recipientName)
	db.QueryRow(
		`SELECT COUNT(*) + 1
		 FROM chama_members cm
		 JOIN chama_members target ON target.chama_id = cm.chama_id AND target.member_id = ? AND target.status = 'active'
		 WHERE cm.chama_id = ? AND cm.status = 'active'
		   AND (cm.joined_at < target.joined_at OR (cm.joined_at = target.joined_at AND cm.id < target.id))`,
		memberID, chamaID,
	).Scan(&queuePos)
	return
}

func addCycleFrequency(base time.Time, frequency string, periods int) (time.Time, error) {
	switch strings.ToLower(strings.TrimSpace(frequency)) {
	case "weekly":
		return base.AddDate(0, 0, 7*periods), nil
	case "biweekly", "bi-weekly", "every two weeks":
		return base.AddDate(0, 0, 14*periods), nil
	case "monthly":
		return base.AddDate(0, periods, 0), nil
	default:
		return time.Time{}, fmt.Errorf("unsupported payout frequency: %s", frequency)
	}
}

type CycleSummary struct {
	CycleNumber       int
	DueDate           string
	TargetAmount      float64
	TotalExpectedPool float64
	TotalCollected    float64
	RecipientName     string
	MembersPaidCount  int
	TotalActive       int
	PercentPaid       int
}

type UserCycleSummary struct {
	HasPaid            bool
	QueuePosition      int
	TotalActive        int
	ExpectedLumpSum    float64
	ExpectedPayoutDate string
}

func GetOrCreateCurrentCycle(db *sql.DB, chamaID int64) (int64, int, string, error) {
	var cycleID int64
	var cycleNumber int
	var dueDate string

	lifecycleStatus, statusErr := GetChamaLifecycleStatus(db, chamaID)
	if statusErr != nil {
		return 0, 0, "", statusErr
	}

	if !strings.EqualFold(lifecycleStatus, "active") {
		return 0, 0, "", fmt.Errorf("Chama must be active before a cycle can begin")
	}

	err := db.QueryRow(
		"SELECT id, cycle_number, due_date FROM cycles WHERE chama_id = ? ORDER BY cycle_number DESC LIMIT 1",
		chamaID,
	).Scan(&cycleID, &cycleNumber, &dueDate)

	if err == sql.ErrNoRows {
		dueDate = time.Now().AddDate(0, 0, 7).Format("2006-01-02")

		var position int
		err = db.QueryRow(
			"SELECT payout_position FROM group_settings WHERE chama_id = ? LIMIT 1",
			chamaID,
		).Scan(&position)
		if err != nil && err != sql.ErrNoRows {
			return 0, 0, "", err
		}

		var recipientID sql.NullInt64
		err = db.QueryRow(
			`SELECT member_id FROM chama_members
			 WHERE chama_id = ? AND status = 'active'
			 ORDER BY joined_at, id
			 LIMIT 1 OFFSET ?`,
			chamaID, position,
		).Scan(&recipientID)
		if err != nil && err != sql.ErrNoRows {
			return 0, 0, "", err
		}

		var recipientValue interface{}
		if recipientID.Valid {
			recipientValue = recipientID.Int64
		}

		result, insertErr := db.Exec(
			`INSERT INTO cycles
			 (chama_id, cycle_number, due_date, recipient_member_id)
			 VALUES (?, 1, ?, ?)`,
			chamaID, dueDate, recipientValue,
		)
		if insertErr != nil {
			return 0, 0, "", insertErr
		}

		cycleID, insertErr = result.LastInsertId()
		if insertErr != nil {
			return 0, 0, "", insertErr
		}

		return cycleID, 1, dueDate, nil
	}

	if err != nil {
		return 0, 0, "", err
	}

	return cycleID, cycleNumber, dueDate, nil
}

func CompleteCurrentCycle(db *sql.DB, chamaID int64) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var lifecycleStatus string

	err = tx.QueryRow(
		"SELECT lifecycle_status FROM chamas WHERE id = ?",
		chamaID,
	).Scan(&lifecycleStatus)
	if err != nil {
		return err
	}

	if !strings.EqualFold(lifecycleStatus, "active") {
		return fmt.Errorf("cannot advance rotation before the Chama is active")
	}

	var cycleID int64
	var cycleNumber int
	var dueDate string
	var status string

	err = tx.QueryRow(`
		SELECT id, cycle_number, due_date, status
		FROM cycles
		WHERE chama_id = ?
		ORDER BY cycle_number DESC
		LIMIT 1
	`, chamaID).Scan(&cycleID, &cycleNumber, &dueDate, &status)
	if err != nil {
		return err
	}

	if status == "completed" {
		return fmt.Errorf("current cycle is already completed")
	}

	var currentRecipient sql.NullInt64
	err = tx.QueryRow(`
		SELECT recipient_member_id
		FROM cycles
		WHERE id = ?
	`, cycleID).Scan(&currentRecipient)
	if err != nil {
		return err
	}

	rows, err := tx.Query(`
		SELECT member_id
		FROM chama_members
		WHERE chama_id = ? AND status = 'active'
		ORDER BY joined_at, id
	`, chamaID)
	if err != nil {
		return err
	}

	var members []int64
	for rows.Next() {
		var memberID int64
		if err := rows.Scan(&memberID); err != nil {
			rows.Close()
			return err
		}
		members = append(members, memberID)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	if len(members) == 0 {
		return fmt.Errorf("no active members in this chama")
	}
	// Load the required contribution amount and configured round count.
	var contributionAmount float64
	var numberOfRounds int
	err = tx.QueryRow(`
	SELECT contribution_amount, COALESCE(number_of_rounds, 0)
	FROM group_settings
	WHERE chama_id = ?
	LIMIT 1
`, chamaID).Scan(&contributionAmount, &numberOfRounds)
	if err != nil {
		return err
	}

	if contributionAmount <= 0 {
		return fmt.Errorf("invalid contribution amount configured")
	}

	// Every active member must have fully paid their contribution.
	var underfundedMembers int
	err = tx.QueryRow(`
	SELECT COUNT(*)
	FROM chama_members cm
	WHERE cm.chama_id = ?
	  AND cm.status = 'active'
	  AND COALESCE((
		SELECT SUM(c.amount)
		FROM contributions c
		WHERE c.chama_id = cm.chama_id
		  AND c.member_id = cm.member_id
		  AND c.cycle_id = ?
		  AND c.status = 'synced'
	  ), 0) < ?
`, chamaID, cycleID, contributionAmount).Scan(&underfundedMembers)
	if err != nil {
		return err
	}

	if underfundedMembers > 0 {
		return fmt.Errorf(
			"cannot complete cycle: %d active member(s) have not fully contributed",
			underfundedMembers,
		)
	}

	// Verify the complete expected pool has been collected.
	var totalCollected float64
	err = tx.QueryRow(`
	SELECT COALESCE(SUM(amount), 0)
	FROM contributions
	WHERE chama_id = ?
	  AND cycle_id = ?
	  AND status = 'synced'
`, chamaID, cycleID).Scan(&totalCollected)
	if err != nil {
		return err
	}

	expectedPool := contributionAmount * float64(len(members))
	if totalCollected < expectedPool {
		return fmt.Errorf(
			"cannot complete cycle: collected %.2f of expected %.2f",
			totalCollected,
			expectedPool,
		)
	}

	if !currentRecipient.Valid {
		return fmt.Errorf("current cycle has no assigned payout recipient")
	}

	currentIndex := -1
	for i, memberID := range members {
		if memberID == currentRecipient.Int64 {
			currentIndex = i
			break
		}
	}

	if currentIndex == -1 {
		return fmt.Errorf("current payout recipient is not an active Chama member")
	}

	nextIndex := (currentIndex + 1) % len(members)

	nextRecipientID := members[nextIndex]

	var frequency string
	err = tx.QueryRow(`
		SELECT frequency
		FROM group_settings
		WHERE chama_id = ?
		LIMIT 1
	`, chamaID).Scan(&frequency)
	if err != nil {
		return err
	}

	parsedDueDate, err := time.Parse("2006-01-02", dueDate)
	if err != nil {
		return err
	}

	nextDueDate, err := addCycleFrequency(parsedDueDate, frequency, 1)
	if err != nil {
		return err
	}

	result, err := tx.Exec(`
    UPDATE cycles
    SET status = 'completed', completed_at = CURRENT_TIMESTAMP
    WHERE id = ? AND status = 'pending'
`, cycleID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}

	if rowsAffected != 1 {
		return fmt.Errorf("cycle was already completed or could not be updated")
	}

	if numberOfRounds > 0 && cycleNumber >= numberOfRounds {
		if _, err := tx.Exec(`
			UPDATE chamas
			SET lifecycle_status = 'closed'
			WHERE id = ?
		`, chamaID); err != nil {
			return err
		}
		return tx.Commit()
	}

	result, err = tx.Exec(`
		INSERT INTO cycles
			(chama_id, cycle_number, due_date, recipient_member_id, status)
		VALUES (?, ?, ?, ?, 'pending')
	`, chamaID, cycleNumber+1, nextDueDate.Format("2006-01-02"), nextRecipientID)
	if err != nil {
		return err
	}

	if _, err := result.LastInsertId(); err != nil {
		return err
	}

	_, err = tx.Exec(`
		UPDATE group_settings
		SET payout_position = ?
		WHERE chama_id = ?
	`, nextIndex, chamaID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func CloseChama(db *sql.DB, chamaID int64) error {
	if chamaID <= 0 {
		return fmt.Errorf("valid chama ID is required")
	}

	result, err := db.Exec(`
		UPDATE chamas
		SET lifecycle_status = 'closed'
		WHERE id = ? AND LOWER(lifecycle_status) IN ('forming', 'active')
	`, chamaID)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected != 1 {
		return fmt.Errorf("Chama is not found or is already closed")
	}
	return nil
}

func GetCycleSummary(db *sql.DB, chamaID int64) (*CycleSummary, error) {
	cycleID, cycleNumber, dueDate, err := GetOrCreateCurrentCycle(db, chamaID)
	if err != nil {
		return nil, err
	}

	var totalActive int
	db.QueryRow("SELECT COUNT(*) FROM chama_members WHERE chama_id = ? AND status = 'active'", chamaID).Scan(&totalActive)

	var targetAmount float64
	db.QueryRow("SELECT contribution_amount FROM group_settings WHERE chama_id = ? LIMIT 1", chamaID).Scan(&targetAmount)

	var totalCollected float64
	db.QueryRow(
		"SELECT COALESCE(SUM(amount), 0) FROM contributions WHERE chama_id = ? AND cycle_id = ? AND status = 'synced'",
		chamaID, cycleID,
	).Scan(&totalCollected)

	var membersPaid int
	db.QueryRow(
		"SELECT COUNT(DISTINCT member_id) FROM contributions WHERE chama_id = ? AND cycle_id = ? AND status = 'synced'",
		chamaID, cycleID,
	).Scan(&membersPaid)

	var recipientName sql.NullString
	db.QueryRow(
		`SELECT m.name FROM cycles c JOIN members m ON c.recipient_member_id = m.id WHERE c.id = ?`,
		cycleID,
	).Scan(&recipientName)

	percentPaid := 0
	if totalActive > 0 {
		percentPaid = (membersPaid * 100) / totalActive
	}

	return &CycleSummary{
		CycleNumber:       cycleNumber,
		DueDate:           dueDate,
		TargetAmount:      targetAmount,
		TotalExpectedPool: targetAmount * float64(totalActive),
		TotalCollected:    totalCollected,
		RecipientName:     recipientName.String,
		MembersPaidCount:  membersPaid,
		TotalActive:       totalActive,
		PercentPaid:       percentPaid,
	}, nil
}

func GetUserCycleSummary(db *sql.DB, chamaID, memberID int64) (*UserCycleSummary, error) {
	cycleID, _, dueDate, err := GetOrCreateCurrentCycle(db, chamaID)
	if err != nil {
		return nil, err
	}

	var paidCount int
	db.QueryRow(
		"SELECT COUNT(*) FROM contributions WHERE chama_id = ? AND cycle_id = ? AND member_id = ? AND status = 'synced'",
		chamaID, cycleID, memberID,
	).Scan(&paidCount)

	_, currentPosition, queuePos := GetPayoutQueueInfo(db, chamaID, memberID)

	var amount float64
	var frequency string
	db.QueryRow("SELECT contribution_amount, frequency FROM group_settings WHERE chama_id = ? LIMIT 1", chamaID).Scan(&amount, &frequency)

	var count int
	db.QueryRow("SELECT COUNT(*) FROM chama_members WHERE chama_id = ? AND status = 'active'", chamaID).Scan(&count)

	expectedPayoutDate := dueDate
	if count > 0 && queuePos > 0 {
		turnsAway := ((queuePos - 1) - (currentPosition % count) + count) % count
		if baseDate, parseErr := time.Parse("2006-01-02", dueDate); parseErr == nil {
			if computed, freqErr := addCycleFrequency(baseDate, frequency, turnsAway); freqErr == nil {
				expectedPayoutDate = computed.Format("2006-01-02")
			}
		}
	}

	return &UserCycleSummary{
		HasPaid:            paidCount > 0,
		QueuePosition:      queuePos,
		TotalActive:        count,
		ExpectedLumpSum:    amount * float64(count),
		ExpectedPayoutDate: expectedPayoutDate,
	}, nil
}
