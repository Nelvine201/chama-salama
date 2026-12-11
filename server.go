package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"chama-salama/internal/multisig"
)

type PendingWithdrawalApproval struct {
	ID                  int64
	ChamaID             int64
	ChamaName           string
	RequesterName       string
	Amount              float64
	Reason              string
	CreatedAt           string
	AdminApproved       bool
	TreasurerApproved   bool
	CurrentMemberSigned bool
}

func renderTemplate(w http.ResponseWriter, status int, file string, data any) {
	tmpl, err := template.ParseFiles(file)
	if err != nil {
		http.Error(w, "Failed to load page template", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if status != http.StatusOK {
		w.WriteHeader(status)
	}
	if err := tmpl.Execute(w, data); err != nil {
		fmt.Printf("template %s execute error: %v\n", file, err)
	}
}

func renderRegisterPage(w http.ResponseWriter, status int, next, message string) {
	renderTemplate(w, status, "register.html", struct {
		Next    string
		Message string
	}{
		Next:    next,
		Message: message,
	})
}

func renderLoginPage(w http.ResponseWriter, status int, next string, authenticated bool, message string) {
	renderTemplate(w, status, "login.html", struct {
		Next          string
		Authenticated bool
		Message       string
	}{
		Next:          next,
		Authenticated: authenticated,
		Message:       message,
	})
}

func startServer(db *sql.DB) {
	startDarajaCallbackWorker(db)
	multisigService := multisig.NewService(db)
	registerDashboardSubpageRoutes(db)
	http.Handle("/", http.FileServer(http.Dir("docs")))
	registerAuthRoutes(db)

	http.HandleFunc("/register-page", func(w http.ResponseWriter, r *http.Request) {
		renderRegisterPage(w, http.StatusOK, safeNextPath(r.URL.Query().Get("next")), "")
	})
	http.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		name := strings.TrimSpace(r.FormValue("name"))
		phone := strings.TrimSpace(r.FormValue("phone"))
		email := strings.TrimSpace(r.FormValue("email"))
		password := r.FormValue("password")
		termsAccepted := r.FormValue("terms_accepted") == "true"
		next := safeNextPath(r.FormValue("next"))

		_, err := CreateMember(db, name, phone, email, password, "member", termsAccepted)
		if err != nil {
			renderRegisterPage(w, http.StatusBadRequest, next, err.Error())
			return
		}

		target := "/login-page"
		if next != "" {
			target += "?next=" + url.QueryEscape(next)
		}
		http.Redirect(w, r, target, http.StatusSeeOther)
	})
	http.HandleFunc("/login-page", func(w http.ResponseWriter, r *http.Request) {
		next := safeNextPath(r.URL.Query().Get("next"))
		_, sessionErr := getLoggedInMemberID(r, db)
		renderLoginPage(w, http.StatusOK, next, sessionErr == nil, "")
	})
	http.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		identifier := strings.TrimSpace(r.FormValue("identifier"))
		password := r.FormValue("password")
		next := safeNextPath(r.FormValue("next"))

		member, err := CheckLogin(db, identifier, password)
		if err != nil {
			renderLoginPage(w, http.StatusUnauthorized, next, false, "Invalid phone/email or password.")
			return
		}

		token, err := createSession(db, member.ID)
		if err != nil {
			renderLoginPage(w, http.StatusInternalServerError, next, false, "Failed to create session.")
			return
		}

		setSessionCookie(w, r, token)
		if next == "" {
			next = "/dashboard"
		}
		http.Redirect(w, r, next, http.StatusSeeOther)
	})
	http.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session_token")
		if err == nil {
			deleteSession(db, cookie.Value)
		}
		http.SetCookie(w, &http.Cookie{
			Name:     "session_token",
			Value:    "",
			HttpOnly: true,
			Path:     "/",
			MaxAge:   -1,
		})
		http.Redirect(w, r, "/login-page", http.StatusSeeOther)
	})

	http.HandleFunc("/chama/activate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaID, err := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if err != nil || chamaID <= 0 {
			http.Error(w, "Invalid Chama ID", http.StatusBadRequest)
			return
		}

		role, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil {
			http.Error(w, "You are not a member of this Chama", http.StatusForbidden)
			return
		}

		if !strings.EqualFold(role, "admin") {
			http.Error(w, "Only a Chama admin can activate it", http.StatusForbidden)
			return
		}

		if err := ActivateChama(db, chamaID); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}

		http.Redirect(
			w,
			r,
			"/chama/dashboard?chama_id="+strconv.FormatInt(chamaID, 10),
			http.StatusSeeOther,
		)
	})

	http.HandleFunc("/chama/close", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaID, err := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if err != nil || chamaID <= 0 {
			http.Error(w, "Invalid Chama ID", http.StatusBadRequest)
			return
		}

		role, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil || !strings.EqualFold(role, "admin") {
			http.Error(w, "Only a Chama admin can close it", http.StatusForbidden)
			return
		}

		if err := CloseChama(db, chamaID); err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}

		_ = RecordAuditEvent(db, chamaID, memberID, "Chama closed", "Chama was closed by an administrator.")
		http.Redirect(w, r, "/dashboard?chama_id="+strconv.FormatInt(chamaID, 10), http.StatusSeeOther)
	})

	http.HandleFunc("/profile-page", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		profile, err := GetMemberProfile(db, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load profile:", err)
			return
		}

		saved := profile.NationalID.Valid && profile.NationalID.String != ""
		editing := r.URL.Query().Get("edit") == "true"

		data := struct {
			Saved                 bool
			Editing               bool
			Name                  string
			PreferredFirstName    string
			NationalID            string
			Location              string
			NextOfKin             string
			NextOfKinRelationship string
			NextOfKinIDNumber     string
			NextOfKinPhone        string
			DefaultPayoutMethod   string
			NotifySMS             bool
			NotifyEmail           bool
			Message               string
		}{
			Saved:                 saved,
			Editing:               editing,
			Name:                  profile.Name,
			PreferredFirstName:    profile.PreferredFirstName.String,
			NationalID:            profile.NationalID.String,
			Location:              profile.Location.String,
			NextOfKin:             profile.NextOfKin.String,
			NextOfKinRelationship: profile.NextOfKinRelationship.String,
			NextOfKinIDNumber:     profile.NextOfKinIDNumber.String,
			NextOfKinPhone:        profile.NextOfKinPhone.String,
			DefaultPayoutMethod:   profile.DefaultPayoutMethod.String,
			NotifySMS:             profile.NotifySMS,
			NotifyEmail:           profile.NotifyEmail,
			Message:               strings.TrimSpace(r.URL.Query().Get("message")),
		}

		renderTemplate(w, http.StatusOK, "profile.html", data)
	})

	http.HandleFunc("/profile", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		nationalID := r.FormValue("national_id")
		location := r.FormValue("location")
		nextOfKin := r.FormValue("next_of_kin")
		nextOfKinRelationship := r.FormValue("next_of_kin_relationship")
		nextOfKinIDNumber := r.FormValue("next_of_kin_id_number")
		nextOfKinPhone := r.FormValue("next_of_kin_phone")
		preferredFirstName := r.FormValue("preferred_first_name")
		defaultPayoutMethod := r.FormValue("default_payout_method")
		notifySMS := r.FormValue("notify_sms") == "true"
		notifyEmail := r.FormValue("notify_email") == "true"

		err = UpdateProfile(db, memberID, nationalID, location, nextOfKin, nextOfKinRelationship,
			nextOfKinIDNumber, nextOfKinPhone, preferredFirstName, defaultPayoutMethod, notifySMS, notifyEmail)
		if err != nil {
			fmt.Fprintln(w, "Profile update failed:", err)
			return
		}

		http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
	})
	http.HandleFunc("/contribute-page", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaID, err := strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		if err != nil || chamaID <= 0 {
			http.Redirect(w, r, "/chama/my-chamas", http.StatusSeeOther)
			return
		}
		if _, err := requireChamaRole(db, r, chamaID, "member", "admin", "treasurer"); err != nil {
			http.Error(w, "Active Chama membership required", http.StatusForbidden)
			return
		}

		amount, _, _ := GetGroupSettingsForChama(db, chamaID)
		profile, _ := GetMemberProfile(db, memberID)

		data := struct {
			ChamaID int64
			Amount  float64
			Phone   string
			Message string
		}{
			ChamaID: chamaID,
			Amount:  amount,
			Phone:   profile.Phone.String,
		}

		renderTemplate(w, http.StatusOK, "contribute.html", data)
	})

	http.HandleFunc("/contribute", func(w http.ResponseWriter, r *http.Request) {
		http.Error(
			w,
			"Direct contribution recording is disabled. Use the Chama M-Pesa payment flow.",
			http.StatusGone,
		)
	})
	http.HandleFunc("/contribute-offline", func(w http.ResponseWriter, r *http.Request) {
		http.Error(
			w,
			"Offline contribution recording is currently unavailable.",
			http.StatusGone,
		)
	})

	http.HandleFunc("/sync", func(w http.ResponseWriter, r *http.Request) {
		http.Error(
			w,
			"Contribution syncing is disabled until payment verification is implemented.",
			http.StatusGone,
		)
	})
	http.HandleFunc("/callback", darajaCallbackHandler(db))

	http.HandleFunc("/stk-push", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaIDStr := r.FormValue("chama_id")
		chamaID, err := strconv.ParseInt(chamaIDStr, 10, 64)
		if err != nil || chamaID <= 0 {
			http.Error(w, "Invalid chama ID", http.StatusBadRequest)
			return
		}

		if _, err := GetMemberRoleInChama(db, chamaID, memberID); err != nil {
			http.Error(w, "You must be an active member of this Chama to contribute", http.StatusForbidden)
			return
		}
		lifecycleStatus, err := GetChamaLifecycleStatus(db, chamaID)
		if err != nil {
			http.Error(w, "Could not verify Chama status", http.StatusInternalServerError)
			return
		}

		if !strings.EqualFold(lifecycleStatus, "active") {
			http.Error(
				w,
				"This Chama is still forming. Contributions will be enabled after activation.",
				http.StatusConflict,
			)
			return
		}
		cycleID, _, _, err := GetOrCreateCurrentCycle(db, chamaID)
		if err != nil {
			http.Error(w, "Could not prepare the current contribution cycle", http.StatusInternalServerError)
			return
		}

		renderContributeMessage := func(status int, message string, amount float64, phone string) {
			renderTemplate(w, status, "contribute.html", struct {
				ChamaID int64
				Amount  float64
				Phone   string
				Message string
			}{
				ChamaID: chamaID,
				Amount:  amount,
				Phone:   phone,
				Message: message,
			})
		}

		rawPhone := strings.TrimSpace(r.FormValue("phone"))
		phone, validPhone := normalizeKenyanPhone(rawPhone)
		if !validPhone {
			renderContributeMessage(http.StatusBadRequest, "Enter a valid Kenyan phone number (e.g. 07XXXXXXXX).", 0, rawPhone)
			return
		}
		amountStr := r.FormValue("amount")
		amount, err := strconv.Atoi(amountStr)
		if err != nil || amount <= 0 {
			renderContributeMessage(http.StatusBadRequest, "Amount must be a positive whole number.", 0, phone)
			return
		}

		consumerKey, consumerSecret := getDarajaCredentials()
		if strings.TrimSpace(consumerKey) == "" || strings.TrimSpace(consumerSecret) == "" {
			renderContributeMessage(http.StatusServiceUnavailable, "M-Pesa payment service is not configured.", float64(amount), phone)
			return
		}
		token, err := getAccessToken(consumerKey, consumerSecret)
		if err != nil {
			renderContributeMessage(http.StatusBadGateway, "Failed to reach M-Pesa authorization service: "+err.Error(), float64(amount), phone)
			return
		}

		contributionID, err := CreatePendingSTKContribution(
			db,
			memberID,
			chamaID,
			cycleID,
			float64(amount),
			phone,
		)
		if err != nil {
			renderContributeMessage(http.StatusInternalServerError, "Could not create pending contribution.", float64(amount), phone)
			return
		}

		stkResp, err := sendStkPush(token, phone, amount)
		if err != nil {
			// A transport or response error can be ambiguous: Daraja may have
			// accepted the request even if this application did not receive
			// its response. Keep the attempt pending for reconciliation.
			renderContributeMessage(http.StatusAccepted, "M-Pesa request status is unknown. Your payment attempt has been recorded; please check your ledger or contact support before retrying.", float64(amount), phone)
			return
		}

		if stkResp.ResponseCode != "0" {
			if markErr := MarkSTKContributionFailed(db, contributionID); markErr != nil {
				fmt.Println("Failed to mark rejected STK contribution:", markErr)
			}
			renderContributeMessage(http.StatusBadGateway, "STK push rejected: "+stkResp.ResponseDescription, float64(amount), phone)
			return
		}

		if strings.TrimSpace(stkResp.CheckoutRequestID) == "" {
			renderContributeMessage(http.StatusAccepted, "Daraja accepted the request but returned no checkout ID. The payment attempt remains pending for investigation.", float64(amount), phone)
			return
		}

		if err := AttachSTKCheckoutRequestID(db, contributionID, stkResp.CheckoutRequestID); err != nil {
			renderContributeMessage(http.StatusAccepted, "Daraja accepted the request, but its checkout ID could not be saved. The payment attempt remains pending; please contact support before retrying.", float64(amount), phone)
			return
		}

		renderContributeMessage(http.StatusOK, fmt.Sprintf("Check your phone (%s) to complete the M-Pesa payment.", phone), float64(amount), phone)
	})
	http.HandleFunc("/admin/set-settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}
		chamaID, _ := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if chamaID == 0 {
			chamaID, _ = strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		}
		memberID, err := requireChamaRole(db, r, chamaID, "admin")
		if err != nil {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}

		existing, _ := GetGroupSettingsByChama(db, chamaID)

		amount, err := strconv.ParseFloat(r.FormValue("amount"), 64)
		if err != nil {
			http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&error=%s", chamaID, url.QueryEscape("Invalid contribution amount")), http.StatusSeeOther)
			return
		}
		frequency := r.FormValue("frequency")

		gracePeriod := 0
		if raw := strings.TrimSpace(r.FormValue("grace_period_days")); raw != "" {
			gracePeriod, err = strconv.Atoi(raw)
			if err != nil {
				http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&error=%s", chamaID, url.QueryEscape("Invalid grace period")), http.StatusSeeOther)
				return
			}
		} else if existing != nil {
			gracePeriod = existing.GracePeriodDays
		}

		penaltyType := strings.TrimSpace(r.FormValue("late_penalty_type"))
		if penaltyType == "" && existing != nil {
			penaltyType = existing.LatePenaltyType
		}

		penaltyAmount := 0.0
		if raw := strings.TrimSpace(r.FormValue("late_penalty_amount")); raw != "" {
			penaltyAmount, err = strconv.ParseFloat(raw, 64)
			if err != nil {
				http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&error=%s", chamaID, url.QueryEscape("Invalid late penalty amount")), http.StatusSeeOther)
				return
			}
		} else if existing != nil {
			penaltyAmount = existing.LatePenaltyAmount
		}

		welfareReserve := 0.0
		if raw := strings.TrimSpace(r.FormValue("welfare_reserve_amount")); raw != "" {
			welfareReserve, err = strconv.ParseFloat(raw, 64)
			if err != nil {
				http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&error=%s", chamaID, url.QueryEscape("Invalid welfare reserve amount")), http.StatusSeeOther)
				return
			}
		} else if existing != nil {
			welfareReserve = existing.WelfareReserveAmount
		}

		err = SetGroupSettingsForChama(db, chamaID, GroupSettings{
			ContributionAmount:   amount,
			Frequency:            frequency,
			GracePeriodDays:      gracePeriod,
			LatePenaltyType:      penaltyType,
			LatePenaltyAmount:    penaltyAmount,
			WelfareReserveAmount: welfareReserve,
		})
		if err != nil {
			http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&error=%s", chamaID, url.QueryEscape(err.Error())), http.StatusSeeOther)
			return
		}

		_ = RecordAuditEvent(db, chamaID, memberID, "Rule change", fmt.Sprintf("Contribution set to KES %.2f (%s).", amount, frequency))
		http.Redirect(w, r, fmt.Sprintf("/rules?chama_id=%d&saved=true", chamaID), http.StatusSeeOther)
	})

	http.HandleFunc("/admin/settings", func(w http.ResponseWriter, r *http.Request) {
		chamaID, _ := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if chamaID == 0 {
			chamaID, _ = strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		}
		if _, err := requireChamaRole(db, r, chamaID, "admin"); err != nil {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}
		settings, err := GetGroupSettingsByChama(db, chamaID)
		if err != nil {
			fmt.Fprintln(w, "Failed to get group settings:", err)
			return
		}

		fmt.Fprintln(w, "Contribution amount:", settings.ContributionAmount)
		fmt.Fprintln(w, "Frequency:", settings.Frequency)

		if settings.PayoutOrder.Valid {
			fmt.Fprintln(w, "Payout order:", settings.PayoutOrder.String)
		} else {
			fmt.Fprintln(w, "Payout order: not set yet")
		}
	})
	http.HandleFunc("/admin/members", func(w http.ResponseWriter, r *http.Request) {
		chamaID, _ := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if chamaID == 0 {
			chamaID, _ = strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		}
		if _, err := requireChamaRole(db, r, chamaID, "admin"); err != nil {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}
		members, err := GetChamaRoster(db, chamaID)
		if err != nil {
			fmt.Fprintln(w, "Failed to get members:", err)
			return
		}

		for _, m := range members {
			fmt.Fprintln(w, m.MemberID, m.Name, m.Role)
		}
	})
	http.HandleFunc("/dashboard", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page?next="+url.QueryEscape("/dashboard"), http.StatusSeeOther)
			return
		}

		profile, err := GetMemberProfile(db, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load profile:", err)
			return
		}
		firstName := strings.Fields(profile.Name)[0]

		chamas, err := GetMemberChamas(db, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load chamas:", err)
			return
		}
		if len(chamas) == 0 {
			requests, _ := GetMyJoinRequests(db, memberID)

			var unreadNotifications int
			db.QueryRow("SELECT COUNT(*) FROM notifications WHERE member_id = ? AND read_at IS NULL", memberID).Scan(&unreadNotifications)

			profileComplete := profile.NationalID.Valid && profile.NationalID.String != ""

			tmpl := template.Must(template.ParseFiles("dashboard-empty.html"))
			tmpl.Execute(w, struct {
				FirstName           string
				ProfileComplete     bool
				Requests            []JoinRequest
				UnreadNotifications int
			}{
				FirstName:           firstName,
				ProfileComplete:     profileComplete,
				Requests:            requests,
				UnreadNotifications: unreadNotifications,
			})
			return
		}

		chamaIDStr := r.URL.Query().Get("chama_id")
		var activeChamaID int64
		var activeRole string
		if chamaIDStr != "" {
			activeChamaID, _ = strconv.ParseInt(chamaIDStr, 10, 64)
		}
		var activeChamaName string
		var activeChamaStatus string
		found := false
		for _, c := range chamas {
			if activeChamaID == 0 || c.ChamaID == activeChamaID {
				activeChamaID = c.ChamaID
				activeChamaName = c.ChamaName
				activeChamaStatus = c.LifecycleStatus
				activeRole = c.Role
				found = true
				break
			}
		}
		if !found {
			http.Redirect(w, r, "/chama/my-chamas", http.StatusSeeOther)
			return
		}

		balance, _ := GetGroupBalanceForChama(db, activeChamaID)
		amount, frequency, _ := GetGroupSettingsForChama(db, activeChamaID)
		contributions, _ := GetRecentContributionsForChama(db, activeChamaID, 10)
		recipientName, _, queuePos := GetPayoutQueueInfo(db, activeChamaID, memberID)

		var totalActive int
		db.QueryRow("SELECT COUNT(*) FROM chama_members WHERE chama_id = ? AND status = 'active'", activeChamaID).Scan(&totalActive)

		var cycleSummary *CycleSummary
		var userSummary *UserCycleSummary
		if strings.EqualFold(activeChamaStatus, "active") {
			cycleSummary, _ = GetCycleSummary(db, activeChamaID)
			userSummary, _ = GetUserCycleSummary(db, activeChamaID, memberID)
		}
		if cycleSummary == nil {
			cycleSummary = &CycleSummary{
				TargetAmount:      amount,
				TotalExpectedPool: amount * float64(totalActive),
				RecipientName:     recipientName,
				TotalActive:       totalActive,
			}
		}
		if userSummary == nil {
			userSummary = &UserCycleSummary{
				QueuePosition:   queuePos,
				TotalActive:     totalActive,
				ExpectedLumpSum: amount * float64(totalActive),
			}
		}

		pendingRequests, _ := GetMyJoinRequests(db, memberID)
		notifications, _ := GetNotifications(db, memberID)

		var unreadNotifications int
		db.QueryRow("SELECT COUNT(*) FROM notifications WHERE member_id = ? AND read_at IS NULL", memberID).Scan(&unreadNotifications)

		var paidCount int
		db.QueryRow("SELECT COUNT(*) FROM contributions WHERE chama_id = ? AND member_id = ? AND status = 'synced'", activeChamaID, memberID).Scan(&paidCount)
		personalPaid := paidCount > 0

		isAdmin := activeRole == "admin"
		isAdminOrTreasurer := isAdmin || activeRole == "treasurer"
		canActivate := false
		activationNote := ""
		if strings.EqualFold(activeChamaStatus, "forming") && isAdmin {
			if actErr := CanActivateChama(db, activeChamaID); actErr != nil {
				activationNote = actErr.Error()
			} else {
				canActivate = true
			}
		}

		data := struct {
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
			FirstName:           firstName,
			ActiveChamaID:       activeChamaID,
			ActiveChamaName:     activeChamaName,
			ActiveChamaStatus:   activeChamaStatus,
			ActiveRole:          activeRole,
			Chamas:              chamas,
			Balance:             balance,
			Amount:              amount,
			Frequency:           frequency,
			Contributions:       contributions,
			RecipientName:       recipientName,
			QueuePosition:       queuePos,
			PersonalPaid:        personalPaid,
			IsAdmin:             isAdmin,
			IsAdminOrTreasurer:  isAdminOrTreasurer,
			CanActivate:         canActivate,
			ActivationNote:      activationNote,
			Cycle:               cycleSummary,
			UserCycle:           userSummary,
			PendingRequests:     pendingRequests,
			UnreadNotifications: unreadNotifications,
			Notifications:       notifications,
		}

		renderTemplate(w, http.StatusOK, "dashboard.html", data)
	})
	http.HandleFunc("/withdraw/request-page", func(w http.ResponseWriter, r *http.Request) {
		_, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}
		chamaID, err := strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		if err != nil || chamaID <= 0 {
			http.Redirect(w, r, "/chama/my-chamas", http.StatusSeeOther)
			return
		}
		if _, err := requireChamaRole(db, r, chamaID, "member", "admin", "treasurer"); err != nil {
			http.Error(w, "Active Chama membership required", http.StatusForbidden)
			return
		}
		renderTemplate(w, http.StatusOK, "withdraw-request.html", struct {
			ChamaID int64
			Message string
		}{ChamaID: chamaID})
	})

	http.HandleFunc("/withdraw/request", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		requestedBy, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaID, err := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if err != nil || chamaID <= 0 {
			http.Error(w, "Invalid chama ID", http.StatusBadRequest)
			return
		}
		if _, err := requireChamaRole(db, r, chamaID, "member", "admin", "treasurer"); err != nil {
			http.Error(w, "Active Chama membership required", http.StatusForbidden)
			return
		}

		amountStr := r.FormValue("amount")
		amount, err := strconv.ParseFloat(amountStr, 64)
		if err != nil {
			renderTemplate(w, http.StatusBadRequest, "withdraw-request.html", struct {
				ChamaID int64
				Message string
			}{ChamaID: chamaID, Message: "Invalid withdrawal amount."})
			return
		}

		reason := r.FormValue("reason")

		withdrawalID, err := CreateWithdrawal(db, requestedBy, chamaID, amount, reason)
		if err != nil {
			renderTemplate(w, http.StatusBadRequest, "withdraw-request.html", struct {
				ChamaID int64
				Message string
			}{ChamaID: chamaID, Message: err.Error()})
			return
		}

		var requesterName string
		db.QueryRow("SELECT name FROM members WHERE id = ?", requestedBy).Scan(&requesterName)
		CreateNotification(db, requestedBy, "Withdrawal request submitted", fmt.Sprintf("Withdrawal request of KES %.2f submitted, pending approval.", amount), "withdrawal_submitted")
		CreateChamaNotificationWithReference(db, chamaID, requestedBy, "New Withdrawal Request", fmt.Sprintf("New Withdrawal Request from %s for KES %.2f", requesterName, amount), "withdrawal_request", withdrawalID)

		_ = withdrawalID
		http.Redirect(w, r, "/dashboard?chama_id="+strconv.FormatInt(chamaID, 10), http.StatusSeeOther)
	})

	http.HandleFunc("/withdraw/approve-page", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		var role string
		err = db.QueryRow(
			"SELECT role FROM chama_members WHERE member_id = ? AND status = 'active' AND role IN ('admin', 'treasurer') ORDER BY CASE role WHEN 'admin' THEN 0 ELSE 1 END LIMIT 1",
			memberID,
		).Scan(&role)
		if err != nil {
			http.Error(w, "Admin or treasurer approval required", http.StatusForbidden)
			return
		}

		rows, err := db.Query(
			"SELECT w.id, w.chama_id, c.name, m.name, w.amount, COALESCE(w.reason, ''), COALESCE(w.created_at, ''), "+
				"EXISTS(SELECT 1 FROM withdrawal_approvals wa WHERE wa.withdrawal_id = w.id AND wa.approver_role = 'ADMIN' AND wa.status = 'SIGNED'), "+
				"EXISTS(SELECT 1 FROM withdrawal_approvals wa WHERE wa.withdrawal_id = w.id AND wa.approver_role = 'TREASURER' AND wa.status = 'SIGNED'), "+
				"EXISTS(SELECT 1 FROM withdrawal_approvals wa WHERE wa.withdrawal_id = w.id AND wa.member_id = ?) "+
				"FROM withdrawals w JOIN chamas c ON c.id = w.chama_id JOIN members m ON m.id = w.requested_by "+
				"WHERE w.status = 'pending' AND w.requested_by <> ? "+
				"AND EXISTS(SELECT 1 FROM chama_members cm WHERE cm.chama_id = w.chama_id AND cm.member_id = ? AND cm.status = 'active' AND cm.role IN ('admin', 'treasurer')) "+
				"ORDER BY w.created_at DESC",
			memberID, memberID, memberID,
		)
		if err != nil {
			http.Error(w, "Failed to load withdrawal approvals", http.StatusInternalServerError)
			return
		}
		defer rows.Close()

		var withdrawals []PendingWithdrawalApproval
		for rows.Next() {
			var item PendingWithdrawalApproval
			var adminApproved, treasurerApproved, currentMemberSigned int
			if err := rows.Scan(&item.ID, &item.ChamaID, &item.ChamaName, &item.RequesterName, &item.Amount, &item.Reason, &item.CreatedAt, &adminApproved, &treasurerApproved, &currentMemberSigned); err != nil {
				http.Error(w, "Failed to read withdrawal approvals", http.StatusInternalServerError)
				return
			}
			item.AdminApproved = adminApproved == 1
			item.TreasurerApproved = treasurerApproved == 1
			item.CurrentMemberSigned = currentMemberSigned == 1
			withdrawals = append(withdrawals, item)
		}
		if err := rows.Err(); err != nil {
			http.Error(w, "Failed to read withdrawal approvals", http.StatusInternalServerError)
			return
		}

		tmpl := template.Must(template.ParseFiles("withdraw-approve.html"))
		tmpl.Execute(w, struct {
			Role        string
			Withdrawals []PendingWithdrawalApproval
		}{Role: role, Withdrawals: withdrawals})
	})

	http.HandleFunc("/withdraw/approve", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		withdrawalID, err := strconv.ParseInt(r.FormValue("withdrawal_id"), 10, 64)
		if err != nil || withdrawalID <= 0 {
			http.Error(w, "Invalid withdrawal ID", http.StatusBadRequest)
			return
		}

		var requestedBy, chamaID int64
		var amount float64
		err = db.QueryRow("SELECT requested_by, chama_id, amount FROM withdrawals WHERE id = ? AND status = 'pending'", withdrawalID).Scan(&requestedBy, &chamaID, &amount)
		if err != nil {
			http.Error(w, "Withdrawal request not found", http.StatusNotFound)
			return
		}
		if requestedBy == memberID {
			http.Error(w, "You cannot approve your own withdrawal request", http.StatusForbidden)
			return
		}

		role, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil || (role != "admin" && role != "treasurer") {
			http.Error(w, "Admin or treasurer approval required", http.StatusForbidden)
			return
		}

		if err := multisigService.RecordApproval(r.Context(), withdrawalID, memberID, role); err != nil {
			http.Error(w, "Approval failed: "+err.Error(), http.StatusBadRequest)
			return
		}

		var status string
		if err := db.QueryRow("SELECT status FROM withdrawals WHERE id = ?", withdrawalID).Scan(&status); err != nil {
			http.Error(w, "Failed to read withdrawal status", http.StatusInternalServerError)
			return
		}
		if status == "DISBURSED" {
			CreateNotification(db, requestedBy, "Withdrawal approved", fmt.Sprintf("Your withdrawal request of KES %.2f has been approved by both the Admin and Treasurer.", amount), "withdrawal_approved")
		} else {
			CreateNotification(db, requestedBy, "Withdrawal approval recorded", fmt.Sprintf("An approval was recorded for your KES %.2f withdrawal request. The other required approver still needs to sign.", amount), "withdrawal_approval")
		}
		http.Redirect(w, r, "/withdraw/approve-page", http.StatusSeeOther)
	})
	http.HandleFunc("/withdraw/reject", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		withdrawalID, err := strconv.ParseInt(r.FormValue("withdrawal_id"), 10, 64)
		if err != nil || withdrawalID <= 0 {
			http.Error(w, "Invalid withdrawal ID", http.StatusBadRequest)
			return
		}

		var requestedBy, chamaID int64
		var amount float64

		err = db.QueryRow(
			"SELECT requested_by, chama_id, amount FROM withdrawals WHERE id = ? AND status = 'pending'",
			withdrawalID,
		).Scan(&requestedBy, &chamaID, &amount)
		if err != nil {
			http.Error(w, "Withdrawal request not found or no longer pending", http.StatusNotFound)
			return
		}

		if requestedBy == memberID {
			http.Error(w, "You cannot reject your own withdrawal request", http.StatusForbidden)
			return
		}

		role, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil || (role != "admin" && role != "treasurer") {
			http.Error(w, "Admin or treasurer approval required", http.StatusForbidden)
			return
		}

		result, err := db.Exec(
			"UPDATE withdrawals SET status = 'rejected' WHERE id = ? AND status = 'pending'",
			withdrawalID,
		)
		if err != nil {
			http.Error(w, "Failed to reject withdrawal", http.StatusInternalServerError)
			return
		}

		rowsAffected, err := result.RowsAffected()
		if err != nil {
			http.Error(w, "Failed to verify withdrawal rejection", http.StatusInternalServerError)
			return
		}
		if rowsAffected != 1 {
			http.Error(w, "Withdrawal request is no longer pending", http.StatusConflict)
			return
		}

		CreateNotification(
			db,
			requestedBy,
			"Withdrawal rejected",
			fmt.Sprintf("Your withdrawal request of KES %.2f was rejected.", amount),
			"withdrawal_rejected",
		)

		http.Redirect(w, r, "/notifications", http.StatusSeeOther)
	})
	http.HandleFunc("/api/notifications", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Error(w, "Not authenticated", http.StatusUnauthorized)
			return
		}

		afterID, err := strconv.ParseInt(r.URL.Query().Get("after_id"), 10, 64)
		if err != nil || afterID < 0 {
			http.Error(w, "Invalid notification cursor", http.StatusBadRequest)
			return
		}

		notifications, err := GetNotificationsAfter(db, memberID, afterID)
		if err != nil {
			http.Error(w, "Failed to load notifications", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(notifications); err != nil {
			return
		}
	})

	http.HandleFunc("/notifications", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}
		notifications, err := GetNotifications(db, memberID)
		if err != nil {
			http.Error(w, "Failed to load notifications", http.StatusInternalServerError)
			return
		}
		_ = MarkNotificationsRead(db, memberID)
		renderTemplate(w, http.StatusOK, "notifications.html", struct{ Notifications []Notification }{notifications})
	})

	http.HandleFunc("/chama/discover", func(w http.ResponseWriter, r *http.Request) {
		chamas, err := GetPublicChamas(db)
		if err != nil {
			http.Error(w, "Failed to load public chamas", http.StatusInternalServerError)
			return
		}
		phone := ""
		if memberID, sessionErr := getLoggedInMemberID(r, db); sessionErr == nil {
			if profile, profileErr := GetMemberProfile(db, memberID); profileErr == nil {
				phone = profile.Phone.String
			}
		}
		tmpl := template.Must(template.ParseFiles("chama-discover.html"))
		tmpl.Execute(w, struct {
			Chamas []PublicChama
			Phone  string
		}{Chamas: chamas, Phone: phone})
	})

	http.HandleFunc("/chama/join", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			next := "/chama/discover"
			if id := r.FormValue("chama_id"); id != "" {
				next = "/chama/discover?chama_id=" + url.QueryEscape(id)
			}
			http.Redirect(w, r, "/login-page?next="+url.QueryEscape(next), http.StatusSeeOther)
			return
		}
		chamaID, err := strconv.ParseInt(r.FormValue("chama_id"), 10, 64)
		if err != nil {
			http.Error(w, "Invalid chama ID", http.StatusBadRequest)
			return
		}
		if err := CreateJoinRequest(db, chamaID, memberID, strings.TrimSpace(r.FormValue("phone")),
			strings.TrimSpace(r.FormValue("note")), r.FormValue("agreed_to_rules") == "on"); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/chama/pending-requests", http.StatusSeeOther)
	})

	http.HandleFunc("/chama/pending-requests", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}
		requests, err := GetMyJoinRequests(db, memberID)
		if err != nil {
			http.Error(w, "Failed to load requests", http.StatusInternalServerError)
			return
		}
		tmpl := template.Must(template.ParseFiles("chama-pending-requests.html"))
		tmpl.Execute(w, struct{ Requests []JoinRequest }{Requests: requests})
	})

	http.HandleFunc("/chama/member-requests", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}
		chamaID, err := strconv.ParseInt(r.URL.Query().Get("chama_id"), 10, 64)
		if err != nil {
			http.Error(w, "Invalid chama ID", http.StatusBadRequest)
			return
		}
		role, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil || role != "admin" {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}
		requests, err := GetAdminJoinRequests(db, chamaID)
		if err != nil {
			http.Error(w, "Failed to load member requests", http.StatusInternalServerError)
			return
		}
		var chamaName string
		db.QueryRow("SELECT name FROM chamas WHERE id = ?", chamaID).Scan(&chamaName)
		tmpl := template.Must(template.ParseFiles("chama-member-requests.html"))
		tmpl.Execute(w, struct {
			ChamaID   int64
			ChamaName string
			Requests  []JoinRequest
		}{chamaID, chamaName, requests})
	})

	http.HandleFunc("/chama/member-requests/review", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}
		requestID, err := strconv.ParseInt(r.FormValue("request_id"), 10, 64)
		if err != nil {
			http.Error(w, "Invalid request ID", http.StatusBadRequest)
			return
		}
		chamaID := r.FormValue("chama_id")
		approve := r.FormValue("action") == "approve"
		if err := ReviewJoinRequest(db, requestID, memberID, approve); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		http.Redirect(w, r, "/chama/member-requests?chama_id="+chamaID, http.StatusSeeOther)
	})

	http.HandleFunc("/chama/my-chamas", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		cards, err := GetMemberChamaCards(db, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load chamas:", err)
			return
		}

		data := struct{ Cards []ChamaCard }{Cards: cards}
		tmpl := template.Must(template.ParseFiles("create-chama.html"))
		tmpl.Execute(w, data)
	})
	http.HandleFunc("/chama/dashboard", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/dashboard?chama_id="+r.URL.Query().Get("chama_id"), http.StatusSeeOther)
	})

	http.HandleFunc("/chama/create-page", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if _, err := getLoggedInMemberID(r, db); err != nil {
			http.Redirect(w, r, "/login-page?next="+url.QueryEscape("/chama/create-page"), http.StatusSeeOther)
			return
		}

		tmpl := template.Must(template.ParseFiles("chama-create-form.html"))
		tmpl.Execute(w, nil)
	})

	http.HandleFunc("/chama/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}
		if err := requireSameOrigin(r); err != nil {
			http.Error(w, "Invalid request origin", http.StatusForbidden)
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page?next="+url.QueryEscape("/chama/create-page"), http.StatusSeeOther)
			return
		}

		maxParticipants, err := strconv.Atoi(r.FormValue("max_participants"))
		if err != nil {
			fmt.Fprintln(w, "Invalid maximum participants")
			return
		}

		numberOfRounds, err := strconv.Atoi(r.FormValue("number_of_rounds"))
		if err != nil {
			fmt.Fprintln(w, "Invalid number of rounds")
			return
		}

		gracePeriodDays, err := strconv.Atoi(r.FormValue("grace_period_days"))
		if err != nil {
			fmt.Fprintln(w, "Invalid grace period")
			return
		}

		approvalThreshold, err := strconv.Atoi(r.FormValue("approval_threshold"))
		if err != nil {
			fmt.Fprintln(w, "Invalid approval threshold")
			return
		}

		contributionAmount, err := strconv.ParseFloat(r.FormValue("contribution_amount"), 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid contribution amount")
			return
		}

		latePenaltyAmount, err := strconv.ParseFloat(r.FormValue("late_penalty_amount"), 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid late penalty amount")
			return
		}

		welfareReserveAmount, err := strconv.ParseFloat(r.FormValue("welfare_reserve_amount"), 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid welfare reserve amount")
			return
		}

		config := ChamaConfig{
			Name:                  strings.TrimSpace(r.FormValue("name")),
			Description:           strings.TrimSpace(r.FormValue("description")),
			StartDate:             r.FormValue("start_date"),
			MaxParticipants:       maxParticipants,
			ContributionAmount:    contributionAmount,
			Frequency:             r.FormValue("frequency"),
			NumberOfRounds:        numberOfRounds,
			PayoutMethod:          r.FormValue("payout_method"),
			GracePeriodDays:       gracePeriodDays,
			LatePenaltyType:       r.FormValue("late_penalty_type"),
			LatePenaltyAmount:     latePenaltyAmount,
			WelfareReserveAmount:  welfareReserveAmount,
			ApprovalThreshold:     approvalThreshold,
			PayoutDestinationType: r.FormValue("payout_destination_type"),
			PaybillNumber:         strings.TrimSpace(r.FormValue("paybill_number")),
			TillNumber:            strings.TrimSpace(r.FormValue("till_number")),
			TreasurerPhone:        strings.TrimSpace(r.FormValue("treasurer_phone")),
			TreasurerAccountName:  strings.TrimSpace(r.FormValue("treasurer_account_name")),
		}

		_, err = CreateChamaWithSettings(db, config, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to create chama:", err)
			return
		}

		http.Redirect(w, r, "/chama/my-chamas", http.StatusSeeOther)
	})

	http.HandleFunc("/chama/roster", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaIDStr := r.URL.Query().Get("chama_id")
		chamaID, err := strconv.ParseInt(chamaIDStr, 10, 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid chama ID")
			return
		}

		roster, err := GetChamaRoster(db, chamaID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load roster:", err)
			return
		}

		role, _ := GetMemberRoleInChama(db, chamaID, memberID)
		isAdmin := role == "admin"

		var chamaName, lifecycleStatus string
		db.QueryRow("SELECT name, lifecycle_status FROM chamas WHERE id = ?", chamaID).Scan(&chamaName, &lifecycleStatus)

		isForming := strings.EqualFold(lifecycleStatus, "forming")
		canActivate := false
		activationNote := ""
		if isForming && isAdmin {
			if actErr := CanActivateChama(db, chamaID); actErr != nil {
				activationNote = actErr.Error()
			} else {
				canActivate = true
			}
		}

		data := struct {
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
			ChamaID:         chamaID,
			ChamaName:       chamaName,
			LifecycleStatus: lifecycleStatus,
			IsForming:       isForming,
			Roster:          roster,
			IsAdmin:         isAdmin,
			CanActivate:     canActivate,
			ActivationNote:  activationNote,
			Message:         strings.TrimSpace(r.URL.Query().Get("message")),
		}

		renderTemplate(w, http.StatusOK, "chama-roster.html", data)
	})
	http.HandleFunc("/chama/invite", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaIDStr := r.FormValue("chama_id")
		chamaID, err := strconv.ParseInt(chamaIDStr, 10, 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid chama ID")
			return
		}

		// Only the Chama admin can assign roles through invitations.
		roleInChama, err := GetMemberRoleInChama(db, chamaID, memberID)
		if err != nil || roleInChama != "admin" {
			http.Error(w, "Admin access required", http.StatusForbidden)
			return
		}

		identifier := strings.TrimSpace(r.FormValue("identifier"))
		role := strings.ToLower(strings.TrimSpace(r.FormValue("role")))
		if role == "" {
			role = "member"
		}

		if role != "member" && role != "treasurer" {
			http.Error(w, "Only member or treasurer roles can be assigned here", http.StatusBadRequest)
			return
		}

		if role == "treasurer" {
			var existingTreasurer int
			err = db.QueryRow(
				"SELECT COUNT(*) FROM chama_members WHERE chama_id = ? AND role = 'treasurer' AND status IN ('active', 'pending')",
				chamaID,
			).Scan(&existingTreasurer)
			if err != nil {
				http.Error(w, "Failed to check Treasurer assignment", http.StatusInternalServerError)
				return
			}
			if existingTreasurer > 0 {
				http.Error(w, "This Chama already has an active or pending Treasurer", http.StatusConflict)
				return
			}
		}

		err = InviteMember(db, chamaID, identifier, role)
		if err != nil {
			http.Error(w, "Invite failed: "+err.Error(), http.StatusBadRequest)
			return
		}

		http.Redirect(w, r, "/chama/roster?chama_id="+chamaIDStr, http.StatusSeeOther)
	})
	http.HandleFunc("/chama/invitations", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		memberName, invitations, err := GetPendingInvitations(db, memberID)
		if err != nil {
			fmt.Fprintln(w, "Failed to load invitations:", err)
			return
		}

		data := struct {
			MemberName  string
			Invitations []PendingInvitation
		}{
			MemberName:  memberName,
			Invitations: invitations,
		}

		tmpl := template.Must(template.ParseFiles("invitations.html"))
		tmpl.Execute(w, data)
	})

	http.HandleFunc("/chama/respond", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			fmt.Fprintln(w, "Please submit this form using POST")
			return
		}

		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Redirect(w, r, "/login-page", http.StatusSeeOther)
			return
		}

		chamaIDStr := r.FormValue("chama_id")
		chamaID, err := strconv.ParseInt(chamaIDStr, 10, 64)
		if err != nil {
			fmt.Fprintln(w, "Invalid chama ID")
			return
		}

		accept := r.FormValue("accept") == "true"

		err = RespondToInvitation(db, chamaID, memberID, accept)
		if err != nil {
			fmt.Fprintln(w, "Failed to respond:", err)
			return
		}

		http.Redirect(w, r, "/chama/my-chamas", http.StatusSeeOther)
	})
	http.HandleFunc("/api/chama/summary", func(w http.ResponseWriter, r *http.Request) {
		memberID, err := getLoggedInMemberID(r, db)
		if err != nil {
			http.Error(w, `{"error":"not logged in"}`, http.StatusUnauthorized)
			return
		}

		chamaIDStr := r.URL.Query().Get("chama_id")
		chamaID, err := strconv.ParseInt(chamaIDStr, 10, 64)
		if err != nil {
			http.Error(w, `{"error":"invalid chama id"}`, http.StatusBadRequest)
			return
		}

		var chamaName string
		db.QueryRow("SELECT name FROM chamas WHERE id = ?", chamaID).Scan(&chamaName)

		cycle, err := GetCycleSummary(db, chamaID)
		if err != nil {
			http.Error(w, `{"error":"failed to load cycle"}`, http.StatusInternalServerError)

			return
		}
		user, err := GetUserCycleSummary(db, chamaID, memberID)
		if err != nil {
			http.Error(w, `{"error":"failed to load user summary"}`, http.StatusInternalServerError)
			return
		}

		response := map[string]interface{}{
			"chama_id":   chamaID,
			"chama_name": chamaName,
			"current_cycle": map[string]interface{}{
				"cycle_number":             cycle.CycleNumber,
				"due_date":                 cycle.DueDate,
				"target_amount_per_member": cycle.TargetAmount,
				"total_expected_pool":      cycle.TotalExpectedPool,
				"total_collected_pool":     cycle.TotalCollected,
				"active_recipient_name":    cycle.RecipientName,
				"members_paid_count":       cycle.MembersPaidCount,
				"total_active_members":     cycle.TotalActive,
			},
			"user_summary": map[string]interface{}{
				"user_id":                memberID,
				"has_paid_current_cycle": user.HasPaid,
				"queue_position":         user.QueuePosition,
				"expected_payout_date":   user.ExpectedPayoutDate,
				"estimated_lump_sum":     user.ExpectedLumpSum,
			},
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(response)
	})

	fmt.Println("Server starting on http://localhost:8080")
	http.ListenAndServe(":8080", nil)
}
