package datasync_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hisab-sathi-api/internal/auth"
	"hisab-sathi-api/internal/database"
	"hisab-sathi-api/internal/datasync"
)

// ফাঁকা পরীক্ষার Postgres লাগে: TEST_DATABASE_URL=... go test ./...
func server(t *testing.T) (call func(method, path string, body any) (map[string]any, int)) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL নেই")
	}
	t.Setenv("DATABASE_URL", url)
	t.Setenv("JWT_SECRET", "test")
	db, err := database.Open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if _, err := db.Exec(context.Background(), `DELETE FROM users WHERE phone = '01700000001'`); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	r := gin.New()
	auth.New(db).Register(r)
	datasync.New(db).Register(r)

	token := ""
	call = func(method, path string, body any) (map[string]any, int) {
		t.Helper()
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		size := w.Body.Len()
		var rd io.Reader = w.Body
		if w.Header().Get("Content-Encoding") == "gzip" {
			if rd, err = gzip.NewReader(w.Body); err != nil {
				t.Fatal(err)
			}
		}
		out := map[string]any{}
		if err := json.NewDecoder(rd).Decode(&out); err != nil {
			t.Fatal(err)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %v", method, path, w.Code, out)
		}
		return out, size
	}
	res, _ := call("POST", "/auth/register", gin.H{"phone": "01700000001", "pin": "12345"})
	token = res["token"].(string)
	return call
}

func customer(i int, updated int64) gin.H {
	return gin.H{"uid": fmt.Sprintf("c%d", i), "ledger": "pabo", "name": "রহিম", "created_at": 1, "updated_at": updated}
}

func TestPhotosArriveInSmallBatches(t *testing.T) {
	call := server(t)
	const n = 60 // একসাথে ৭ MB-র বেশি
	want := map[string]string{}
	for i := range n {
		cu := customer(i, 1)
		photo := "data:image/jpeg;base64," + strings.Repeat(fmt.Sprintf("%04d", i), 32<<10)
		cu["photo"] = photo
		sum := md5.Sum([]byte(photo))
		want[cu["uid"].(string)] = hex.EncodeToString(sum[:])
		call("POST", "/sync/push", gin.H{"customers": []gin.H{cu}})
	}
	res, size := call("GET", "/sync/pull?since=0&photos=0", nil)
	if size > 100<<10 {
		t.Fatalf("pull %d বাইট", size)
	}
	var left []string
	for _, x := range res["customers"].([]any) {
		m := x.(map[string]any)
		if _, has := m["photo"]; has || m["photo_hash"] != want[m["uid"].(string)] {
			t.Fatalf("ছবি/hash ভুল: %v", m["uid"])
		}
		left = append(left, m["uid"].(string))
	}
	got := 0
	for len(left) > 0 {
		res, _ := call("POST", "/sync/photos", gin.H{"uids": left})
		b, _ := json.Marshal(res)
		if len(b) > 2<<20 {
			t.Fatalf("এক ভাগ %d বাইট", len(b))
		}
		got += len(res["photos"].([]any))
		left = left[len(res["done"].([]any)):]
	}
	if got != n {
		t.Fatalf("%d/%d ছবি এলো", got, n)
	}
}

func TestMissingPhotoKeepsServerPhoto(t *testing.T) {
	call := server(t)
	photo := func() any {
		res, _ := call("GET", "/sync/pull?since=0", nil) // পুরোনো অ্যাপের মতো
		return res["customers"].([]any)[0].(map[string]any)["photo"]
	}
	cu := customer(1, 1)
	cu["photo"] = "data:x"
	call("POST", "/sync/push", gin.H{"customers": []gin.H{cu}})
	call("POST", "/sync/push", gin.H{"customers": []gin.H{customer(1, 2)}})
	if photo() != "data:x" {
		t.Fatal("ছবি ছাড়া push-এ ছবি মুছে গেছে")
	}
	cu = customer(1, 3)
	cu["photo"] = ""
	call("POST", "/sync/push", gin.H{"customers": []gin.H{cu}})
	if photo() != "" {
		t.Fatal("ছবি মোছা হয়নি")
	}
}

func TestUserTypeAndIncomeRoundTrip(t *testing.T) {
	call := server(t)
	call("POST", "/auth/profile", gin.H{"user_type": "job"})
	res, _ := call("POST", "/auth/login", gin.H{"phone": "01700000001", "pin": "12345"})
	if res["user_type"] != "job" {
		t.Fatal(res)
	}
	call("POST", "/sync/push", gin.H{"expenses": []gin.H{
		{"uid": "a", "kind": "income", "category": "বেতন", "amount": 5, "date": 1, "updated_at": 1},
		{"uid": "b", "category": "বাজার", "amount": 5, "date": 1, "updated_at": 1},
	}})
	res, _ = call("GET", "/sync/pull?since=0&photos=0", nil)
	kinds := map[any]any{}
	for _, x := range res["expenses"].([]any) {
		kinds[x.(map[string]any)["uid"]] = x.(map[string]any)["kind"]
	}
	if kinds["a"] != "income" || kinds["b"] != "expense" {
		t.Fatal(kinds)
	}
}

func TestListsRoundTrip(t *testing.T) {
	call := server(t)
	items := `[{"name":"আলু","qty":"২ কেজি","price":60,"done":true}]`
	call("POST", "/sync/push", gin.H{"lists": []gin.H{
		{"uid": "l1", "title": "কাঁচা বাজার", "items": items, "category": "বাজার",
			"expense_uid": "e1", "created_at": 1, "updated_at": 2},
	}})
	// পুরোনো বদল নতুনকে মোছে না
	call("POST", "/sync/push", gin.H{"lists": []gin.H{
		{"uid": "l1", "title": "পুরোনো", "items": "[]", "created_at": 1, "updated_at": 1},
	}})
	res, _ := call("GET", "/sync/pull?since=0&photos=0", nil)
	got := res["lists"].([]any)
	if len(got) != 1 {
		t.Fatal(got)
	}
	l := got[0].(map[string]any)
	if l["title"] != "কাঁচা বাজার" || l["items"] != items || l["kind"] != "expense" || l["expense_uid"] != "e1" {
		t.Fatal(l)
	}
}
