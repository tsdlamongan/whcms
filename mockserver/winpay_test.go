package main

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWinpayVirtualAccountLifecycle(t *testing.T) {
	_, ts := newTestServer(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}

	var winpayKey *rsa.PublicKey
	callbackOK := false
	merchant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		sig, _ := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature"))
		callbackOK = rsa.VerifyPKCS1v15(winpayKey, crypto.SHA256,
			winpayDigest("POST", "/hook/v1.0/transfer-va/payment", body, r.Header.Get("X-Timestamp")), sig) == nil
		writeJSON(w, http.StatusOK, map[string]string{"responseCode": "2002500"})
	}))
	defer merchant.Close()

	_, reg := postJSON(t, ts.URL+"/mock/winpay/merchant", map[string]string{
		"partner_id": "P1", "public_key": base64.StdEncoding.EncodeToString(pub), "callback_url": merchant.URL + "/hook",
	})
	der, _ := base64.StdEncoding.DecodeString(reg["public_key"].(string))
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatal(err)
	}
	winpayKey = parsed.(*rsa.PublicKey)

	call := func(path, externalID string, signer *rsa.PrivateKey, payload any) map[string]any {
		t.Helper()
		body, _ := json.Marshal(payload)
		timestamp := time.Now().In(time.FixedZone("WIB", 7*60*60)).Format(time.RFC3339)
		sig, err := rsa.SignPKCS1v15(rand.Reader, signer, crypto.SHA256, winpayDigest("POST", path, body, timestamp))
		if err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest(http.MethodPost, ts.URL+path, bytes.NewReader(body))
		req.Header.Set("X-Timestamp", timestamp)
		req.Header.Set("X-Partner-Id", "P1")
		req.Header.Set("X-External-Id", externalID)
		req.Header.Set("X-Signature", base64.StdEncoding.EncodeToString(sig))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return decodeBody(t, resp)
	}
	create := map[string]any{
		"virtualAccountName": "Budi Santoso", "trxId": "INV-1", "virtualAccountTrxType": "c",
		"totalAmount": winpayMoney{"25000.00", "IDR"}, "expiredDate": "2030-01-01T00:00:00+07:00",
		"additionalInfo": map[string]string{"channel": "BCA"},
	}

	stranger, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wantField(t, call("/v1.0/transfer-va/create-va", "e1", stranger, create), "responseCode", "4012700")
	created := call("/v1.0/transfer-va/create-va", "e2", key, create)
	wantField(t, created, "responseCode", "2002700")
	wantField(t, call("/v1.0/transfer-va/create-va", "e2", key, create), "responseCode", "4092700")
	wantField(t, call("/v1.0/transfer-va/create-va", "e3", key, create), "responseCode", "4092701")

	data := created["virtualAccountData"].(map[string]any)
	status := map[string]any{"virtualAccountNo": data["virtualAccountNo"], "additionalInfo": map[string]any{
		"contractId": data["additionalInfo"].(map[string]any)["contractId"], "trxId": "INV-1", "channel": "BCA",
	}}
	flag := func(externalID string) any {
		return call("/v1.0/transfer-va/status", externalID, key, status)["virtualAccountData"].(map[string]any)["paymentFlagStatus"]
	}
	if got := flag("e4"); got != "01" {
		t.Fatalf("before payment flag = %v, want 01", got)
	}
	postJSON(t, ts.URL+"/mock/winpay/pay/INV-1", nil)
	if !callbackOK {
		t.Fatal("callback was not sent with a valid WinPay signature")
	}
	if got := flag("e5"); got != "00" {
		t.Fatalf("after payment flag = %v, want 00", got)
	}
}
