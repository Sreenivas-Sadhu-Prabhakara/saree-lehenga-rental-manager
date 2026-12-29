package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	data := filepath.Join(dir, "test-data.json")
	store, err := OpenStore(data)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(NewServer(store, os.DirFS("web")))
	t.Cleanup(ts.Close)
	return ts, data
}

func post(t *testing.T, ts *httptest.Server, path, body string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := readAll(resp)
	return resp, b
}

func readAll(resp *http.Response) (string, error) {
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			if err.Error() == "EOF" {
				return sb.String(), nil
			}
			return sb.String(), nil
		}
	}
}

// The core guarantee over HTTP: a second booking that overlaps the first is
// refused with 409, not recorded.
func TestDoubleBookingRefused(t *testing.T) {
	ts, _ := newTestServer(t)
	post(t, ts, "/api/piece", `{"id":"S-1","name":"Red Banarasi","cleaningDays":2}`)

	resp, _ := post(t, ts, "/api/booking", `{"pieceId":"S-1","customer":"Asha","outDate":"2099-02-10","returnDue":"2099-02-12","deposit":"5,000","rentalFee":"2,000","cleaningDays":2}`)
	if resp.StatusCode != 200 {
		t.Fatalf("first booking status %d", resp.StatusCode)
	}

	// Overlapping (inside the cleaning window) must be refused.
	resp2, body2 := post(t, ts, "/api/booking", `{"pieceId":"s1","customer":"Beth","outDate":"2099-02-13","returnDue":"2099-02-15","deposit":"5,000","rentalFee":"2,000","cleaningDays":2}`)
	if resp2.StatusCode != http.StatusConflict {
		t.Fatalf("overlapping booking status %d, want 409; body=%s", resp2.StatusCode, body2)
	}

	// A later, non-overlapping booking succeeds.
	resp3, body3 := post(t, ts, "/api/booking", `{"pieceId":"S-1","customer":"Beth","outDate":"2099-02-20","returnDue":"2099-02-22","deposit":"5,000","rentalFee":"2,000","cleaningDays":2}`)
	if resp3.StatusCode != 200 {
		t.Fatalf("non-overlapping booking status %d, body=%s", resp3.StatusCode, body3)
	}
}

// The deposit survives a restart (it is on disk), and a bad money string is
// refused with a message rather than silently mis-stored.
func TestPersistAndMoneyValidation(t *testing.T) {
	ts, data := newTestServer(t)
	post(t, ts, "/api/piece", `{"id":"S-1","name":"Gown","cleaningDays":1}`)
	post(t, ts, "/api/booking", `{"pieceId":"S-1","customer":"Asha","outDate":"2099-02-10","returnDue":"2099-02-12","deposit":"1,00,000","rentalFee":"3,000","cleaningDays":1}`)

	// Reopen the store from disk.
	store2, err := OpenStore(data)
	if err != nil {
		t.Fatal(err)
	}
	ts2 := httptest.NewServer(NewServer(store2, os.DirFS("web")))
	defer ts2.Close()
	resp, body := httpGet(t, ts2, "/api/state")
	if resp.StatusCode != 200 {
		t.Fatalf("state status %d", resp.StatusCode)
	}
	var st stateResponse
	if err := json.Unmarshal([]byte(body), &st); err != nil {
		t.Fatal(err)
	}
	if st.Custody.TotalMinor != 10000000 { // 1,00,000.00 in paise
		t.Fatalf("deposit custody after restart = %d, want 10000000", st.Custody.TotalMinor)
	}

	// A malformed deposit is refused.
	resp2, _ := post(t, ts, "/api/booking", `{"pieceId":"S-1","customer":"C","outDate":"2099-05-10","returnDue":"2099-05-12","deposit":"80,50","rentalFee":"0","cleaningDays":1}`)
	if resp2.StatusCode == 200 {
		t.Fatal("a malformed deposit '80,50' was accepted")
	}
}

// A corrupt (empty) data file is refused, not opened as a fresh register.
func TestCorruptFileRefused(t *testing.T) {
	dir := t.TempDir()
	data := filepath.Join(dir, "d.json")
	if err := os.WriteFile(data, []byte(""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(data); err == nil {
		t.Fatal("an empty data file opened without complaint")
	}
}

func httpGet(t *testing.T, ts *httptest.Server, path string) (*http.Response, string) {
	t.Helper()
	resp, err := ts.Client().Get(ts.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := readAll(resp)
	return resp, b
}
