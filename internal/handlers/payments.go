package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Zapharaos/purch-backend/internal/handlers/render"
	"github.com/Zapharaos/purch-backend/internal/logosvc"
	"github.com/Zapharaos/purch-backend/internal/payments"
	"github.com/Zapharaos/purch-backend/internal/purchases"
	"github.com/Zapharaos/purch-backend/internal/storage"
	"github.com/Zapharaos/purch-backend/internal/utils"
)

// paymentError maps payment domain errors to HTTP responses.
func paymentError(w http.ResponseWriter, r *http.Request, err error, msg string) {
	switch {
	case errors.Is(err, payments.ErrNotFound), errors.Is(err, payments.ErrReimbursementNotFound),
		errors.Is(err, payments.ErrPurchaseNotFound):
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, payments.ErrAccountInvalid), errors.Is(err, payments.ErrAccountNameRequired),
		errors.Is(err, payments.ErrAmountInvalid), errors.Is(err, payments.ErrInstallmentsInvalid), errors.Is(err, payments.ErrChannelInvalid),
		errors.Is(err, payments.ErrDebtorRequired), errors.Is(err, payments.ErrItemInvalid), errors.Is(err, payments.ErrQuantityInvalid):
		render.BadRequest(w, r, err)
	case errors.Is(err, payments.ErrAccountInUse):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(render.ErrorResponse{Title: "Conflict", Message: err.Error()})
	default:
		render.Error(w, r, err, msg)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		render.BadRequest(w, r, nil)
		return false
	}
	return true
}

func today() utils.Date {
	now := utils.GetNowTZ()
	return utils.NewDate(now.Year(), now.Month(), now.Day())
}

// ── Accounts ─────────────────────────────────────────────────────────────────

// ListPaymentAccounts godoc
//
//	@ID			ListPaymentAccounts
//	@Summary	List the user's banks and cards
//	@Tags		Payments
//	@Produce	json
//	@Security	Bearer
//	@Success	200	{array}	payments.Account
//	@Router		/api/v1/user/payment-accounts [get]
func ListPaymentAccounts(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	list, err := payments.R().ListAccounts(userID)
	if err != nil {
		paymentError(w, r, err, "List payment accounts")
		return
	}
	render.JSON(w, r, list)
}

// CreatePaymentAccount godoc
//
//	@ID			CreatePaymentAccount
//	@Summary	Create a bank or a card
//	@Tags		Payments
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		body	body		payments.AccountInput	true	"account"
//	@Success	200		{object}	payments.Account
//	@Router		/api/v1/user/payment-accounts [post]
func CreatePaymentAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var in payments.AccountInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Normalize(); err != nil {
		render.BadRequest(w, r, err)
		return
	}
	a, err := payments.R().CreateAccount(userID, in)
	if err != nil {
		paymentError(w, r, err, "Create payment account")
		return
	}
	render.JSON(w, r, a)
}

// UpdatePaymentAccount godoc
//
//	@ID			UpdatePaymentAccount
//	@Summary	Update a bank or a card
//	@Tags		Payments
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		id		path		string					true	"account id"	format(uuid)
//	@Param		body	body		payments.AccountInput	true	"account"
//	@Success	200		{object}	payments.Account
//	@Router		/api/v1/user/payment-accounts/{id} [put]
func UpdatePaymentAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var in payments.AccountInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Normalize(); err != nil {
		render.BadRequest(w, r, err)
		return
	}
	a, err := payments.R().UpdateAccount(userID, id, in)
	if err != nil {
		paymentError(w, r, err, "Update payment account")
		return
	}
	render.JSON(w, r, a)
}

// DeletePaymentAccount godoc
//
//	@ID			DeletePaymentAccount
//	@Summary	Delete a bank or a card (409 payment-account-in-use when payments reference it: archive instead)
//	@Tags		Payments
//	@Security	Bearer
//	@Param		id	path	string	true	"account id"	format(uuid)
//	@Success	204
//	@Failure	409	{object}	render.ErrorResponse
//	@Router		/api/v1/user/payment-accounts/{id} [delete]
func DeletePaymentAccount(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	a, err := payments.R().GetAccount(userID, id)
	if err != nil {
		paymentError(w, r, err, "Delete payment account")
		return
	}
	if err := payments.R().DeleteAccount(userID, id); err != nil {
		paymentError(w, r, err, "Delete payment account")
		return
	}
	if a.LogoStorageKey != "" && storage.R() != nil {
		logosvc.CleanupBlob(a.LogoStorageKey)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Purchase payments ────────────────────────────────────────────────────────

// ListPurchasePayments godoc
//
//	@ID			ListPurchasePayments
//	@Summary	List a purchase's payments (debits and instalments)
//	@Tags		Payments
//	@Produce	json
//	@Security	Bearer
//	@Param		id	path	string	true	"purchase id"	format(uuid)
//	@Success	200	{array}	payments.Payment
//	@Router		/api/v1/user/purchases/{id}/payments [get]
func ListPurchasePayments(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	list, err := payments.R().ListPayments(userID, purchaseID)
	if err != nil {
		paymentError(w, r, err, "List payments")
		return
	}
	render.JSON(w, r, list)
}

// AddPurchasePayment godoc
//
//	@ID				AddPurchasePayment
//	@Summary		Record a payment, or a plan of instalments
//	@Description	installments > 1 splits amountCents into N debits (monthly, or every intervalDays) sharing a planId.
//	@Tags			Payments
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path	string					true	"purchase id"	format(uuid)
//	@Param			body	body	payments.PaymentInput	true	"payment"
//	@Success		200		{array}	payments.Payment
//	@Router			/api/v1/user/purchases/{id}/payments [post]
func AddPurchasePayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var in payments.PaymentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	rows, err := in.BuildPayments(userID, purchaseID, today())
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	if err := payments.R().CreatePayments(userID, purchaseID, rows); err != nil {
		paymentError(w, r, err, "Add payment")
		return
	}
	render.JSON(w, r, rows)
}

// ReplacePurchasePayment godoc
//
//	@ID				ReplacePurchasePayment
//	@Summary		Edit a payment or a whole instalment plan with the creation payload
//	@Description	Replaces the payment — or, when it belongs to a plan, every instalment of the plan — by the payment(s) built from the payload (installments > 1 makes a new plan). Paid flags follow the same rules as on creation.
//	@Tags			Payments
//	@Accept			json
//	@Produce		json
//	@Security		Bearer
//	@Param			id			path	string					true	"purchase id"	format(uuid)
//	@Param			paymentId	path	string					true	"payment id"	format(uuid)
//	@Param			body		body	payments.PaymentInput	true	"payment"
//	@Success		200			{array}	payments.Payment
//	@Router			/api/v1/user/purchases/{id}/payments/{paymentId} [put]
func ReplacePurchasePayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "paymentId")
	if !ok {
		return
	}
	var in payments.PaymentInput
	if !decodeJSON(w, r, &in) {
		return
	}
	rows, err := in.BuildPayments(userID, purchaseID, today())
	if err != nil {
		render.BadRequest(w, r, err)
		return
	}
	if err := payments.R().ReplacePayment(userID, purchaseID, id, rows); err != nil {
		paymentError(w, r, err, "Replace payment")
		return
	}
	render.JSON(w, r, rows)
}

// PatchPurchasePayment godoc
//
//	@ID			PatchPurchasePayment
//	@Summary		Edit one payment / instalment: paid flag, due date and/or amount
//	@Description	Each instalment is edited individually; the plan total becomes the sum of its instalments (purchase price unchanged). amountCents must be > 0.
//	@Tags		Payments
//	@Accept		json
//	@Security	Bearer
//	@Param		id			path	string					true	"purchase id"	format(uuid)
//	@Param		paymentId	path	string					true	"payment id"	format(uuid)
//	@Param		body		body	payments.PaymentPatch	true	"patch"
//	@Success	204
//	@Router		/api/v1/user/purchases/{id}/payments/{paymentId} [patch]
func PatchPurchasePayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "paymentId")
	if !ok {
		return
	}
	var in payments.PaymentPatch
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Validate(); err != nil {
		paymentError(w, r, err, "Patch payment")
		return
	}
	if err := payments.R().PatchPayment(userID, id, in); err != nil {
		paymentError(w, r, err, "Patch payment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeletePurchasePayment godoc
//
//	@ID			DeletePurchasePayment
//	@Summary	Delete a payment (plan=true deletes every instalment of its plan)
//	@Tags		Payments
//	@Security	Bearer
//	@Param		id			path	string	true	"purchase id"	format(uuid)
//	@Param		paymentId	path	string	true	"payment id"	format(uuid)
//	@Param		plan		query	bool	false	"delete the whole plan"
//	@Success	204
//	@Router		/api/v1/user/purchases/{id}/payments/{paymentId} [delete]
func DeletePurchasePayment(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "paymentId")
	if !ok {
		return
	}
	if err := payments.R().DeletePayment(userID, id, r.URL.Query().Get("plan") == "true"); err != nil {
		paymentError(w, r, err, "Delete payment")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Reimbursements (owed by a person) ────────────────────────────────────────

// ListPurchaseReimbursements godoc
//
//	@ID			ListPurchaseReimbursements
//	@Summary	List what people owe the user for a purchase
//	@Tags		Payments
//	@Produce	json
//	@Security	Bearer
//	@Param		id	path	string	true	"purchase id"	format(uuid)
//	@Success	200	{array}	payments.Reimbursement
//	@Router		/api/v1/user/purchases/{id}/reimbursements [get]
func ListPurchaseReimbursements(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	list, err := payments.R().ListReimbursements(userID, purchaseID)
	if err != nil {
		paymentError(w, r, err, "List reimbursements")
		return
	}
	render.JSON(w, r, list)
}

// ListPendingReimbursements godoc
//
//	@ID			ListPendingReimbursements
//	@Summary	List every reimbursement still awaited from people, across purchases
//	@Tags		Payments
//	@Produce	json
//	@Security	Bearer
//	@Success	200	{array}	payments.Reimbursement
//	@Router		/api/v1/user/reimbursements/pending [get]
func ListPendingReimbursements(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	list, err := payments.R().ListPendingReimbursements(userID)
	if err != nil {
		paymentError(w, r, err, "List pending reimbursements")
		return
	}
	render.JSON(w, r, list)
}

// AddPurchaseReimbursement godoc
//
//	@ID			AddPurchaseReimbursement
//	@Summary	Record money a person owes for a purchase
//	@Tags		Payments
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		id		path		string						true	"purchase id"	format(uuid)
//	@Param		body	body		payments.ReimbursementInput	true	"reimbursement"
//	@Success	200		{object}	payments.Reimbursement
//	@Router		/api/v1/user/purchases/{id}/reimbursements [post]
func AddPurchaseReimbursement(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	var in payments.ReimbursementInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Normalize(); err != nil {
		render.BadRequest(w, r, err)
		return
	}
	rb, err := payments.R().CreateReimbursement(userID, purchaseID, in)
	if err != nil {
		paymentError(w, r, err, "Add reimbursement")
		return
	}
	render.JSON(w, r, rb)
}

// PatchPurchaseReimbursement godoc
//
//	@ID			PatchPurchaseReimbursement
//	@Summary	Mark a reimbursement received (default today) or pending
//	@Tags		Payments
//	@Accept		json
//	@Security	Bearer
//	@Param		id				path	string						true	"purchase id"		format(uuid)
//	@Param		reimbursementId	path	string						true	"reimbursement id"	format(uuid)
//	@Param		body			body	payments.ReimbursementPatch	true	"patch"
//	@Success	204
//	@Router		/api/v1/user/purchases/{id}/reimbursements/{reimbursementId} [patch]
func PatchPurchaseReimbursement(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "reimbursementId")
	if !ok {
		return
	}
	var in payments.ReimbursementPatch
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Received && in.ReceivedAt.IsZero() {
		in.ReceivedAt = today()
	}
	if err := payments.R().PatchReimbursement(userID, id, in); err != nil {
		paymentError(w, r, err, "Patch reimbursement")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// UpdatePurchaseReimbursement godoc
//
//	@ID			UpdatePurchaseReimbursement
//	@Summary	Edit a reimbursement (debtor, amount, dates, article, quantity, note)
//	@Tags		Payments
//	@Accept		json
//	@Produce	json
//	@Security	Bearer
//	@Param		id				path		string						true	"purchase id"		format(uuid)
//	@Param		reimbursementId	path		string						true	"reimbursement id"	format(uuid)
//	@Param		body			body		payments.ReimbursementInput	true	"reimbursement"
//	@Success	200				{object}	payments.Reimbursement
//	@Router		/api/v1/user/purchases/{id}/reimbursements/{reimbursementId} [put]
func UpdatePurchaseReimbursement(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	purchaseID, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	id, ok := ParseParamUUID(w, r, "reimbursementId")
	if !ok {
		return
	}
	var in payments.ReimbursementInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := in.Normalize(); err != nil {
		render.BadRequest(w, r, err)
		return
	}
	rb, err := payments.R().UpdateReimbursement(userID, purchaseID, id, in)
	if err != nil {
		paymentError(w, r, err, "Update reimbursement")
		return
	}
	render.JSON(w, r, rb)
}

// DeletePurchaseReimbursement godoc
//
//	@ID			DeletePurchaseReimbursement
//	@Summary	Delete a reimbursement
//	@Tags		Payments
//	@Security	Bearer
//	@Param		id				path	string	true	"purchase id"		format(uuid)
//	@Param		reimbursementId	path	string	true	"reimbursement id"	format(uuid)
//	@Success	204
//	@Router		/api/v1/user/purchases/{id}/reimbursements/{reimbursementId} [delete]
func DeletePurchaseReimbursement(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "reimbursementId")
	if !ok {
		return
	}
	if err := payments.R().DeleteReimbursement(userID, id); err != nil {
		paymentError(w, r, err, "Delete reimbursement")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ── Account logos ────────────────────────────────────────────────────────────

// UploadPaymentAccountLogo godoc
//
//	@ID				UploadPaymentAccountLogo
//	@Summary		Upload/replace the logo of a bank or card
//	@Description	Multipart form: "file" (SVG, PNG, JPEG or GIF).
//	@Tags			Payments
//	@Accept			mpfd
//	@Produce		json
//	@Security		Bearer
//	@Param			id		path		string	true	"account id"	format(uuid)
//	@Param			file	formData	file	true	"logo file (svg/png/jpeg/gif)"
//	@Success		200		{object}	payments.Account
//	@Router			/api/v1/user/payment-accounts/{id}/logo [post]
func UploadPaymentAccountLogo(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	if storage.R() == nil {
		render.Error(w, r, logosvc.ErrStorageUnavailable, "Upload payment account logo")
		return
	}
	if _, err := payments.R().GetAccount(userID, id); err != nil {
		paymentError(w, r, err, "Upload payment account logo")
		return
	}
	file, ok := readLogoFile(w, r)
	if !ok {
		return
	}
	defer file.Close()
	data, mimeType, ext, err := logosvc.ReadValidated(file)
	if err != nil {
		renderLogoError(w, r, err, "Upload payment account logo")
		return
	}
	key := "account-logos/" + userID.String() + "/" + id.String() + ext
	if _, err := storage.R().Save(key, bytes.NewReader(data)); err != nil {
		render.Error(w, r, err, "Upload payment account logo")
		return
	}
	prev, err := payments.R().SetAccountLogo(userID, id, key, mimeType)
	if err != nil {
		logosvc.CleanupBlob(key)
		paymentError(w, r, err, "Upload payment account logo")
		return
	}
	if prev != "" && prev != key {
		logosvc.CleanupBlob(prev)
	}
	a, err := payments.R().GetAccount(userID, id)
	if err != nil {
		paymentError(w, r, err, "Upload payment account logo")
		return
	}
	render.JSON(w, r, a)
}

// GetPaymentAccountLogo godoc
//
//	@ID			GetPaymentAccountLogo
//	@Summary	Download the logo of a bank or card
//	@Tags		Payments
//	@Produce	octet-stream
//	@Security	Bearer
//	@Param		id	path		string	true	"account id"	format(uuid)
//	@Success	200	{file}		binary
//	@Router		/api/v1/user/payment-accounts/{id}/logo [get]
func GetPaymentAccountLogo(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	a, err := payments.R().GetAccount(userID, id)
	if err != nil {
		paymentError(w, r, err, "Get payment account logo")
		return
	}
	if a.LogoStorageKey == "" || storage.R() == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	rc, err := storage.R().Open(a.LogoStorageKey)
	if err != nil {
		render.Error(w, r, err, "Get payment account logo")
		return
	}
	defer rc.Close()
	serveLogoInline(w, purchases.SharedReference{LogoMimeType: a.LogoMimeType}, rc)
}

// DeletePaymentAccountLogo godoc
//
//	@ID			DeletePaymentAccountLogo
//	@Summary	Remove the logo of a bank or card
//	@Tags		Payments
//	@Security	Bearer
//	@Param		id	path	string	true	"account id"	format(uuid)
//	@Success	204
//	@Router		/api/v1/user/payment-accounts/{id}/logo [delete]
func DeletePaymentAccountLogo(w http.ResponseWriter, r *http.Request) {
	userID, ok := GetUserIDFromContext(r)
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	id, ok := ParseParamUUID(w, r, "id")
	if !ok {
		return
	}
	prev, err := payments.R().SetAccountLogo(userID, id, "", "")
	if err != nil {
		paymentError(w, r, err, "Delete payment account logo")
		return
	}
	if prev != "" && storage.R() != nil {
		logosvc.CleanupBlob(prev)
	}
	w.WriteHeader(http.StatusNoContent)
}
