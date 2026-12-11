package main

import "database/sql"

type Notification struct {
	ID          int64
	Title       string
	Message     string
	Type        string
	ReferenceID sql.NullInt64
	ReadAt      sql.NullString
	CreatedAt   string
}

type NotificationToast struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Message   string `json:"message"`
	Type      string `json:"type"`
	CreatedAt string `json:"created_at"`
}

func GetNotificationsAfter(db *sql.DB, memberID, afterID int64) ([]NotificationToast, error) {
	query := `
		SELECT id, title, message, type, created_at
		FROM notifications
		WHERE member_id = ? AND id > ?
		ORDER BY id ASC
		LIMIT 20
	`
	if afterID == 0 {
		// Establish the initial cursor from the newest existing notification.
		query = `
			SELECT id, title, message, type, created_at
			FROM notifications
			WHERE member_id = ? AND id > ?
			ORDER BY id DESC
			LIMIT 1
		`
	}

	rows, err := db.Query(query, memberID, afterID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []NotificationToast
	for rows.Next() {
		var n NotificationToast
		if err := rows.Scan(&n.ID, &n.Title, &n.Message, &n.Type, &n.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, n)
	}
	return result, rows.Err()
}

func CreateChamaAdminNotification(db *sql.DB, chamaID int64, title, message, notificationType string) error {
	rows, err := db.Query(`
		SELECT member_id
		FROM chama_members
		WHERE chama_id = ? AND role = 'admin' AND status = 'active'
	`, chamaID)
	if err != nil {
		return err
	}

	var adminIDs []int64
	for rows.Next() {
		var memberID int64
		if err := rows.Scan(&memberID); err != nil {
			rows.Close()
			return err
		}
		adminIDs = append(adminIDs, memberID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, memberID := range adminIDs {
		if err := CreateNotification(db, memberID, title, message, notificationType); err != nil {
			return err
		}
	}
	return nil
}

func GetNotifications(db *sql.DB, memberID int64) ([]Notification, error) {
	rows, err := db.Query(`SELECT id, title, message, type, reference_id, read_at, created_at
        FROM notifications WHERE member_id = ? ORDER BY id DESC`, memberID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Notification
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Title, &n.Message, &n.Type, &n.ReferenceID, &n.ReadAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		result = append(result, n)
	}
	return result, rows.Err()
}

func MarkNotificationsRead(db *sql.DB, memberID int64) error {
	_, err := db.Exec(
		"UPDATE notifications SET read_at = CURRENT_TIMESTAMP WHERE member_id = ? AND read_at IS NULL",
		memberID,
	)
	return err
}

func CreateNotification(db *sql.DB, memberID int64, title, message, notificationType string) error {
	_, err := db.Exec("INSERT INTO notifications (member_id, title, message, type) VALUES (?, ?, ?, ?)", memberID, title, message, notificationType)
	return err
}

func CreateChamaNotification(db *sql.DB, chamaID int64, excludeMemberID int64, title, message, notificationType string) error {
	rows, err := db.Query("SELECT member_id FROM chama_members WHERE chama_id = ? AND status = 'active' AND member_id != ?", chamaID, excludeMemberID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var memberID int64
		if err := rows.Scan(&memberID); err != nil {
			return err
		}
		if err := CreateNotification(db, memberID, title, message, notificationType); err != nil {
			return err
		}
	}
	return rows.Err()
}

func CreateNotificationWithReference(db *sql.DB, memberID int64, title, message, notificationType string, referenceID int64) error {
	_, err := db.Exec("INSERT INTO notifications (member_id, title, message, type, reference_id) VALUES (?, ?, ?, ?, ?)", memberID, title, message, notificationType, referenceID)
	return err
}

func CreateChamaNotificationWithReference(db *sql.DB, chamaID, excludeMemberID int64, title, message, notificationType string, referenceID int64) error {
	rows, err := db.Query("SELECT member_id FROM chama_members WHERE chama_id = ? AND status = 'active' AND member_id != ?", chamaID, excludeMemberID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var memberID int64
		if err := rows.Scan(&memberID); err != nil {
			return err
		}
		if err := CreateNotificationWithReference(db, memberID, title, message, notificationType, referenceID); err != nil {
			return err
		}
	}
	return rows.Err()
}
