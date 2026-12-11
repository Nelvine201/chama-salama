package main

import (
	"database/sql"
	"fmt"
	"strings"
)

type GroupSettings struct {
	ID                   int64
	ChamaID              int64
	ContributionAmount   float64
	Frequency            string
	GracePeriodDays      int
	LatePenaltyType      string
	LatePenaltyAmount    float64
	WelfareReserveAmount float64
	PayoutOrder          sql.NullString
}

func SetGroupSettingsForChama(db *sql.DB, chamaID int64, update GroupSettings) error {
	if chamaID <= 0 {
		return fmt.Errorf("valid chama ID is required")
	}
	if update.ContributionAmount <= 0 {
		return fmt.Errorf("contribution amount must be greater than zero")
	}
	freq := strings.ToLower(strings.TrimSpace(update.Frequency))
	if freq != "weekly" && freq != "biweekly" && freq != "monthly" {
		return fmt.Errorf("frequency must be weekly, biweekly, or monthly")
	}
	if update.GracePeriodDays < 0 {
		return fmt.Errorf("grace period cannot be negative")
	}
	penaltyType := strings.ToLower(strings.TrimSpace(update.LatePenaltyType))
	if penaltyType == "" {
		penaltyType = "none"
	}
	if penaltyType != "none" && penaltyType != "fixed" && penaltyType != "percentage" {
		return fmt.Errorf("invalid late penalty type")
	}
	if penaltyType == "percentage" && (update.LatePenaltyAmount <= 0 || update.LatePenaltyAmount > 100) {
		return fmt.Errorf("late penalty percentage must be between 0 and 100")
	}
	if penaltyType == "fixed" && update.LatePenaltyAmount <= 0 {
		return fmt.Errorf("fixed late penalty must be greater than zero")
	}
	if penaltyType == "none" {
		update.LatePenaltyAmount = 0
	}
	if update.WelfareReserveAmount < 0 {
		return fmt.Errorf("welfare reserve cannot be negative")
	}
	if update.WelfareReserveAmount >= update.ContributionAmount {
		return fmt.Errorf("welfare reserve must be less than contribution amount")
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM group_settings WHERE chama_id = ?", chamaID).Scan(&count); err != nil {
		return err
	}

	if count == 0 {
		_, err := db.Exec(
			`INSERT INTO group_settings (
				chama_id, contribution_amount, frequency, number_of_rounds, payout_method,
				grace_period_days, late_penalty_type, late_penalty_amount, welfare_reserve_amount
			) VALUES (?, ?, ?, 1, 'fixed_rotation', ?, ?, ?, ?)`,
			chamaID, update.ContributionAmount, freq,
			update.GracePeriodDays, penaltyType, update.LatePenaltyAmount, update.WelfareReserveAmount,
		)
		return err
	}

	_, err := db.Exec(
		`UPDATE group_settings
		 SET contribution_amount = ?,
		     frequency = ?,
		     grace_period_days = ?,
		     late_penalty_type = ?,
		     late_penalty_amount = ?,
		     welfare_reserve_amount = ?
		 WHERE chama_id = ?`,
		update.ContributionAmount, freq,
		update.GracePeriodDays, penaltyType, update.LatePenaltyAmount, update.WelfareReserveAmount,
		chamaID,
	)
	return err
}

func GetGroupSettingsByChama(db *sql.DB, chamaID int64) (*GroupSettings, error) {
	var s GroupSettings
	err := db.QueryRow(
		`SELECT id, chama_id, contribution_amount, frequency, grace_period_days,
		        late_penalty_type, late_penalty_amount, welfare_reserve_amount, payout_order
		 FROM group_settings
		 WHERE chama_id = ?
		 LIMIT 1`,
		chamaID,
	).Scan(
		&s.ID, &s.ChamaID, &s.ContributionAmount, &s.Frequency,
		&s.GracePeriodDays, &s.LatePenaltyType, &s.LatePenaltyAmount,
		&s.WelfareReserveAmount, &s.PayoutOrder,
	)
	if err != nil {
		return nil, err
	}
	return &s, nil
}
