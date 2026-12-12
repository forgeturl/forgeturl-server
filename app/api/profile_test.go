//go:build cgo

package api

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"forgeturl-server/dal"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func profileTestRouter(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{TranslateError: true, Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { conn.Close() })
	if err = db.AutoMigrate(&dal.Profile{}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE user (id INTEGER PRIMARY KEY, status INTEGER, deleted_at DATETIME)").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO user(id,status) VALUES(1,0),(2,0)").Error; err != nil {
		t.Fatal(err)
	}
	r := gin.New()
	registerProfileRoutes(r, dal.ProfileStore{DB: db}, func(c *gin.Context) int64 {
		return map[string]int64{"test-a": 1, "test-b": 2}[c.GetHeader("X-Token")]
	})
	return r, db
}

func TestProfileLifecycle(t *testing.T) {
	r, db := profileTestRouter(t)
	request := func(owner, body, handle string, code int) string {
		t.Helper()
		method, path := "GET", "/space/profile"
		if body != "" {
			method = "POST"
		}
		if handle != "" {
			path = "/space/publicProfile?handle=" + handle
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Token", owner)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var reply struct {
			Code int
			Data json.RawMessage
		}
		if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil || reply.Code != code || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || (code == 40400) != (w.Code == 404) {
			t.Fatalf("want %d, got %d %s", code, w.Code, w.Body)
		}
		return string(reply.Data)
	}
	publish := `{"action":"publish","uid":2,"revision":0,"name":"A","handle":"User_a","theme":"blue","email":"private","links":[{"platform":"github","value":"https://github.com/example"}]}`
	request("", "", "", 40001)
	request("", publish, "", 40001)
	request("test-a", publish, "", 1)
	if data := request("", "", "USER_a", 1); !strings.Contains(data, "github.com") || strings.Contains(data, "private") || strings.Contains(data, "uid") || strings.Contains(data, "revision") || strings.Contains(data, "published") {
		t.Fatal(data)
	}
	if data := request("test-b", "", "", 1); strings.Contains(data, "github.com") {
		t.Fatal("owner leak")
	}
	request("test-b", publish, "", 40900)
	request("test-a", publish, "", 40901)
	request("test-b", `{"action":"hide","uid":1,"revision":1}`, "", 40901)
	request("test-a", `{"action":"hide","revision":1}`, "", 1)
	request("", "", "user_a", 40400)
	request("test-b", publish, "", 40900)
	if data := request("test-a", "", "", 1); !strings.Contains(data, "github.com") || !strings.Contains(data, `"published":false`) {
		t.Fatal(data)
	}
	update := strings.NewReplacer("User_a", "user_new", `"revision":0`, `"revision":2`).Replace(publish)
	request("test-a", update, "", 1)
	request("", "", "user_a", 40400)
	request("", "", "user_new", 1)
	if err := db.Exec("UPDATE user SET status=2 WHERE id=1").Error; err != nil {
		t.Fatal(err)
	}
	request("", "", "user_new", 40400)
	request("test-a", update, "", 40001)
}

func TestProfileValidation(t *testing.T) {
	for _, h := range []string{"a", "-ab", "admin", "forgeturl", "a/b", "your name"} {
		if validHandle(h) {
			t.Error(h)
		}
	}
	for _, l := range []socialLink{
		{Platform: "website", Value: "javascript:alert(1)"}, {Platform: "github", Value: "https://evilgithuB.com"},
		{Platform: "github", Value: "https://github.com.evil.test/"},
		{Platform: "x", Value: "https://evil.com\\@x.com/"}, {Platform: "qq", Value: "https://evil.test"},
		{Platform: "website", Value: "https://x.com@evil.test"}, {Platform: "instagram", Value: "http://instagram.com"},
		{Platform: "email", Value: "a@b.com?subject=x"}, {Platform: "other", Value: "https://example.com"},
	} {
		if validLink(l) {
			t.Errorf("accepted %v", l)
		}
	}
	if !validLink(socialLink{Platform: "bilibili", Value: "https://space.bilibili.com/12345"}) || validAvatar("data:image/svg+xml,<svg/>") {
		t.Fatal("media validation")
	}
	p := publicFields{Name: "sample", Theme: "blue", Links: []socialLink{{Platform: "wechat", Value: "sample"}}}
	p.Links = append(p.Links, p.Links[0])
	if p.validate() != "duplicate" {
		t.Fatal("duplicate")
	}
}
