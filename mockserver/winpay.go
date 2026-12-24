package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// WinPay SNAP mock. Every request and callback carries
//
//	base64(RSA-SHA256(METHOD:path:hex(sha256(minified body)):X-TIMESTAMP))
//
// signed with the merchant's key for requests and WinPay's key for callbacks.
// POST /mock/winpay/merchant stands in for registering with WinPay.

type winpayMerchant struct {
	PartnerID   string
	PublicKey   *rsa.PublicKey
	CallbackURL string
	key         *rsa.PrivateKey // WinPay's own key
}

type winpayTx struct {
	TrxID      string
	Channel    string
	ContractID string
	VANumber   string
	Amount     string // "25000.00"
	Paid       bool
}

type winpayMoney struct {
	Value    string `json:"value"`
	Currency string `json:"currency"`
}

func winpayDigest(method, path string, body []byte, timestamp string) []byte {
	var compact bytes.Buffer
	if json.Compact(&compact, body) == nil {
		body = compact.Bytes()
	}
	bodyHash := sha256.Sum256(body)
	sum := sha256.Sum256([]byte(method + ":" + path + ":" + hex.EncodeToString(bodyHash[:]) + ":" + timestamp))
	return sum[:]
}

// POST /mock/winpay/merchant registers the merchant and returns WinPay's public key.
func (s *Server) handleWinpayMerchant(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PartnerID   string `json:"partner_id"`
		PublicKey   string `json:"public_key"` // base64 PKIX
		CallbackURL string `json:"callback_url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	der, _ := base64.StdEncoding.DecodeString(req.PublicKey)
	parsed, _ := x509.ParsePKIXPublicKey(der)
	pub, ok := parsed.(*rsa.PublicKey)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "public_key must be a base64 RSA key"})
		return
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	ownDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.mu.Lock()
	s.winpayMerchant = &winpayMerchant{PartnerID: req.PartnerID, PublicKey: pub, CallbackURL: req.CallbackURL, key: key}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"public_key": base64.StdEncoding.EncodeToString(ownDER)})
}

func writeWinpay(w http.ResponseWriter, code, message string, extra map[string]any) {
	out := map[string]any{"responseCode": code, "responseMessage": message}
	for k, v := range extra {
		out[k] = v
	}
	status := 0
	fmt.Sscanf(code[:3], "%d", &status) //nolint:errcheck // codes are constants
	writeJSON(w, status, out)
}

// winpaySigned checks the SNAP headers before calling next. service is the
// two-digit SNAP service code used in error answers.
func (s *Server) winpaySigned(service string, next func(w http.ResponseWriter, body []byte)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			writeWinpay(w, "400"+service+"00", "Bad Request", nil)
			return
		}
		s.mu.Lock()
		m := s.winpayMerchant
		externalID := r.Header.Get("X-External-Id")
		reused := s.winpayExternalIDs[externalID]
		s.winpayExternalIDs[externalID] = true
		s.mu.Unlock()
		if m == nil || r.Header.Get("X-Partner-Id") != m.PartnerID {
			writeWinpay(w, "404"+service+"16", "Partner not found", nil)
			return
		}
		timestamp := r.Header.Get("X-Timestamp")
		_, tsErr := time.Parse("2006-01-02T15:04:05+07:00", timestamp)
		sig, sigErr := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature"))
		if tsErr != nil || sigErr != nil ||
			rsa.VerifyPKCS1v15(m.PublicKey, crypto.SHA256, winpayDigest(r.Method, r.URL.Path, body, timestamp), sig) != nil {
			writeWinpay(w, "401"+service+"00", "Invalid signature", nil)
			return
		}
		if externalID == "" || reused {
			writeWinpay(w, "409"+service+"00", "Cannot use same X-EXTERNAL-ID in same day", nil)
			return
		}
		next(w, body)
	}
}

// winpayCreate stores a new transaction, or returns nil when trxID was used before.
func (s *Server) winpayCreate(trxID, channel, amount string) *winpayTx {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, dup := s.winpayTxs[trxID]; dup {
		return nil
	}
	seq := len(s.winpayTxs) + 1
	tx := &winpayTx{TrxID: trxID, Channel: channel, Amount: amount, ContractID: fmt.Sprintf("mock-contract-%d", seq)}
	if channel != "QRIS" {
		tx.VANumber = fmt.Sprintf("   22691%09d", seq) // the bank prefix is padded to 8 characters
	}
	s.winpayTxs[trxID] = tx
	return tx
}

func (s *Server) winpayFind(trxID, contractID string) *winpayTx {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx := s.winpayTxs[trxID]
	if tx == nil || tx.ContractID != contractID {
		return nil
	}
	cp := *tx
	return &cp
}

// POST /v1.0/transfer-va/create-va
func (s *Server) handleWinpayCreateVA(w http.ResponseWriter, body []byte) {
	var req struct {
		Name           string      `json:"virtualAccountName"`
		TrxID          string      `json:"trxId"`
		TotalAmount    winpayMoney `json:"totalAmount"`
		TrxType        string      `json:"virtualAccountTrxType"`
		ExpiredDate    string      `json:"expiredDate"`
		AdditionalInfo struct {
			Channel string `json:"channel"`
		} `json:"additionalInfo"`
	}
	if json.Unmarshal(body, &req) != nil || req.TrxID == "" || req.TrxType != "c" || req.ExpiredDate == "" ||
		len(req.Name) < 5 || len(req.Name) > 24 || !strings.HasSuffix(req.TotalAmount.Value, ".00") || req.AdditionalInfo.Channel == "" {
		writeWinpay(w, "4002702", "Invalid Mandatory Field", nil)
		return
	}
	tx := s.winpayCreate(req.TrxID, req.AdditionalInfo.Channel, req.TotalAmount.Value)
	if tx == nil {
		writeWinpay(w, "4092701", "Duplicate trxId", nil)
		return
	}
	writeWinpay(w, "2002700", "Success", map[string]any{"virtualAccountData": map[string]any{
		"partnerServiceId": tx.VANumber[:8], "customerNo": tx.VANumber[8:], "virtualAccountNo": tx.VANumber,
		"virtualAccountName": req.Name, "trxId": tx.TrxID, "totalAmount": req.TotalAmount,
		"expiredDate": req.ExpiredDate, "virtualAccountTrxType": "c",
		"additionalInfo": map[string]string{"channel": tx.Channel, "contractId": tx.ContractID},
	}})
}

// POST /v1.0/transfer-va/status
func (s *Server) handleWinpayVAStatus(w http.ResponseWriter, body []byte) {
	var req struct {
		VANumber       string `json:"virtualAccountNo"`
		AdditionalInfo struct {
			ContractID string `json:"contractId"`
			TrxID      string `json:"trxId"`
			Channel    string `json:"channel"`
		} `json:"additionalInfo"`
	}
	_ = json.Unmarshal(body, &req)
	tx := s.winpayFind(req.AdditionalInfo.TrxID, req.AdditionalInfo.ContractID)
	if tx == nil || tx.VANumber != req.VANumber || tx.Channel != req.AdditionalInfo.Channel {
		writeWinpay(w, "4042601", "Transaction Not Found", nil)
		return
	}
	flag := "01"
	if tx.Paid {
		flag = "00"
	}
	writeWinpay(w, "2002600", "Successful", map[string]any{"virtualAccountData": map[string]any{
		"virtualAccountNo": tx.VANumber, "paymentFlagStatus": flag,
		"totalAmount": winpayMoney{Value: tx.Amount, Currency: "IDR"},
	}})
}

// POST /v1.0/qr/qr-mpm-generate
func (s *Server) handleWinpayCreateQRIS(w http.ResponseWriter, body []byte) {
	var req struct {
		PartnerReferenceNo string      `json:"partnerReferenceNo"`
		Amount             winpayMoney `json:"amount"`
		ValidityPeriod     string      `json:"validityPeriod"`
	}
	if json.Unmarshal(body, &req) != nil || req.PartnerReferenceNo == "" || req.Amount.Value == "" || req.ValidityPeriod == "" {
		writeWinpay(w, "4004702", "Invalid mandatory field", nil)
		return
	}
	tx := s.winpayCreate(req.PartnerReferenceNo, "QRIS", req.Amount.Value)
	if tx == nil {
		writeWinpay(w, "4094701", "Duplicate partnerReferenceNo", nil)
		return
	}
	writeWinpay(w, "2004700", "Success", map[string]any{
		"partnerReferenceNo": tx.TrxID,
		"qrContent":          nil,
		"qrUrl":              s.cfg.BaseURL + "/scqr/get_image_qr?payid=" + url.QueryEscape(tx.ContractID),
		"additionalInfo":     map[string]any{"contractId": tx.ContractID, "expiredAt": req.ValidityPeriod, "isStatic": false},
	})
}

// POST /v1.0/qr/qr-mpm-query
func (s *Server) handleWinpayQRISStatus(w http.ResponseWriter, body []byte) {
	var req struct {
		PartnerReferenceNo string `json:"originalPartnerReferenceNo"`
		ServiceCode        string `json:"serviceCode"`
		AdditionalInfo     struct {
			ContractID string `json:"contractId"`
		} `json:"additionalInfo"`
	}
	_ = json.Unmarshal(body, &req)
	tx := s.winpayFind(req.PartnerReferenceNo, req.AdditionalInfo.ContractID)
	if tx == nil || req.ServiceCode != "47" {
		writeWinpay(w, "4005101", "Invalid field format", nil)
		return
	}
	status, desc := "07", "Not Found" // what the real sandbox answers before a payment
	if tx.Paid {
		status, desc = "00", "Success"
	}
	writeWinpay(w, "2005100", "Success", map[string]any{
		"originalPartnerReferenceNo": tx.TrxID, "serviceCode": "47",
		"latestTransactionStatus": status, "transactionStatusDesc": desc,
		"amount": winpayMoney{Value: tx.Amount, Currency: "IDR"}, "feeAmount": winpayMoney{Value: "14.00", Currency: "IDR"},
	})
}

// GET /scqr/get_image_qr is the QR picture the real API links to.
func (s *Server) handleWinpayQRImage(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "image/svg+xml")
	_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" width="220" height="220"><rect width="220" height="220" fill="#fff"/><path d="M20 20h60v60H20zM140 20h60v60h-60zM20 140h60v60H20z"/></svg>`)
}

// POST /mock/winpay/pay/{trxId} marks a transaction paid and sends the signed callback.
func (s *Server) handleWinpayPay(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	tx, m := s.winpayTxs[r.PathValue("trxId")], s.winpayMerchant
	var paid winpayTx
	if tx != nil {
		tx.Paid = true
		paid = *tx
	}
	s.mu.Unlock()
	if tx == nil || m == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "transaction not found"})
		return
	}
	status, reply, err := s.sendWinpayCallback(m, paid)
	if err != nil {
		log.Printf("winpay mock: callback to %s failed: %v", m.CallbackURL, err)
	}
	writeJSON(w, http.StatusOK, map[string]any{"callback_status": status, "callback_reply": reply})
}

// sendWinpayCallback appends a path to the registered URL and signs the result, like the real API.
func (s *Server) sendWinpayCallback(m *winpayMerchant, tx winpayTx) (int, json.RawMessage, error) {
	target := m.CallbackURL + "/v1.0/transfer-va/payment"
	payload := map[string]any{
		"virtualAccountNo": tx.VANumber, "trxId": tx.TrxID, "paymentRequestId": tx.ContractID,
		"paidAmount":     winpayMoney{Value: tx.Amount, Currency: "IDR"},
		"additionalInfo": map[string]string{"contractId": tx.ContractID, "channel": tx.Channel},
	}
	if tx.Channel == "QRIS" {
		target = m.CallbackURL + "/v1.0/qr/qr-mpm-notify"
		payload = map[string]any{
			"originalReferenceNo": tx.ContractID, "originalPartnerReferenceNo": tx.TrxID, "latestTransactionStatus": "00",
			"amount":         winpayMoney{Value: strings.TrimSuffix(tx.Amount, ".00"), Currency: "IDR"},
			"additionalInfo": map[string]string{"channel": "QRIS", "contractId": tx.ContractID, "brandName": "DANA"},
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	callback, err := url.Parse(target)
	if err != nil {
		return 0, nil, err
	}
	timestamp := time.Now().In(time.FixedZone("WIB", 7*60*60)).Format(time.RFC3339)
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, winpayDigest(http.MethodPost, callback.Path, body, timestamp))
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Timestamp", timestamp)
	req.Header.Set("X-Partner-Id", m.PartnerID)
	req.Header.Set("X-External-Id", tx.ContractID)
	req.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(sig))
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only body
	var reply json.RawMessage
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&reply)
	return resp.StatusCode, reply, err
}
