package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"forgeturl-server/dal"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type profileData struct {
	Handle string `json:"handle"`
	publicFields
}

type profileRequest struct {
	profileData
	Action   string `json:"action"`
	Revision int64  `json:"revision"`
}

func RegisterProfiles(router *gin.Engine) {
	registerProfileRoutes(router, dal.Profiles(), func(c *gin.Context) int64 {
		return dal.C.GetXToken(c.Request.Context(), c.GetHeader("X-Token"))
	})
}

func registerProfileRoutes(router *gin.Engine, store dal.ProfileStore, owner func(*gin.Context) int64) {
	profile := router.Group("/space", func(c *gin.Context) { c.Header("Cache-Control", "private, no-store") })
	profile.GET("/publicProfile", func(c *gin.Context) {
		h := strings.ToLower(c.Query("handle"))
		if !validHandle(h) {
			missingProfile(c)
			return
		}
		p, err := store.Public(c.Request.Context(), h)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			missingProfile(c)
			return
		}
		if err != nil {
			profileError(c, 50000, "unavailable")
			return
		}
		respondProfile(c, p, false)
	})
	private := profile.Group("", func(c *gin.Context) {
		uid := owner(c)
		if uid <= 0 {
			profileError(c, 40001, "login")
			c.Abort()
			return
		}
		c.Set("profileOwner", uid)
	})
	private.GET("/profile", func(c *gin.Context) {
		p, err := store.ByOwner(c.Request.Context(), c.GetInt64("profileOwner"))
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusOK, gin.H{"code": 1, "data": gin.H{"revision": 0, "published": false}})
			return
		}
		if err != nil {
			profileError(c, 50000, "unavailable")
			return
		}
		respondProfile(c, p, true)
	})
	private.POST("/profile", func(c *gin.Context) {
		var r profileRequest
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10)
		if err := c.ShouldBindJSON(&r); err != nil || r.Revision < 0 || (r.Action != "publish" && r.Action != "hide") {
			profileError(c, 40000, "invalid")
			return
		}
		hide := r.Action == "hide"
		p := dal.Profile{UID: c.GetInt64("profileOwner"), Revision: r.Revision, Published: !hide}
		if !hide {
			p.Handle = strings.ToLower(strings.TrimSpace(r.Handle))
			if !validHandle(p.Handle) {
				profileError(c, 40000, "handle")
				return
			}
			if issue := r.validate(); issue != "" {
				profileError(c, 40000, issue)
				return
			}
			b, err := json.Marshal(r.publicFields)
			if err != nil {
				profileError(c, 40000, "invalid")
				return
			}
			p.Content = string(b)
		}
		err := store.Save(c.Request.Context(), p, hide)
		switch {
		case errors.Is(err, gorm.ErrDuplicatedKey):
			profileError(c, 40900, "taken")
		case errors.Is(err, dal.ErrStaleProfile):
			profileError(c, 40901, "changed")
		case errors.Is(err, gorm.ErrRecordNotFound):
			profileError(c, 40001, "login")
		case err != nil:
			profileError(c, 50000, "unavailable")
		default:
			c.JSON(http.StatusOK, gin.H{"code": 1, "data": gin.H{"revision": r.Revision + 1, "published": !hide}})
		}
	})
}

func profileError(c *gin.Context, code int, msg string) {
	c.JSON(http.StatusOK, gin.H{"code": code, "msg": msg})
}

func missingProfile(c *gin.Context) {
	c.JSON(http.StatusNotFound, gin.H{"code": 40400, "msg": "missing"})
}

func respondProfile(c *gin.Context, p dal.Profile, private bool) {
	result := profileData{Handle: p.Handle}
	if err := json.Unmarshal([]byte(p.Content), &result.publicFields); err != nil {
		profileError(c, 50000, "unavailable")
		return
	}
	if !private {
		c.JSON(http.StatusOK, gin.H{"code": 1, "data": result})
		return
	}
	c.JSON(http.StatusOK, gin.H{"code": 1, "data": struct {
		profileData
		Published bool  `json:"published"`
		Revision  int64 `json:"revision"`
	}{result, p.Published, p.Revision}})
}
