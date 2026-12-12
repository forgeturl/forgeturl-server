package api

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type socialLink struct {
	Platform string `json:"platform"`
	Value    string `json:"value"`
	Label    string `json:"label"`
}
type publicFields struct {
	Name   string       `json:"name"`
	Bio    string       `json:"bio"`
	Avatar string       `json:"avatar"`
	Theme  string       `json:"theme"`
	Links  []socialLink `json:"links"`
}

var handles = regexp.MustCompile("^[a-z0-9][a-z0-9_-]{2,29}$")
var accounts = regexp.MustCompile("^[a-zA-Z0-9_-]{2,64}$")
var addresses = regexp.MustCompile("^[a-zA-Z0-9._+-]+@[a-zA-Z0-9.-]+[.][a-zA-Z]{2,63}$")

func validHandle(h string) bool {
	switch h {
	case "forgeturl", "admin", "administrator", "support", "help", "official", "system", "security", "root", "login", "api", "profile", "contact":
		return false
	}
	return handles.MatchString(h)
}

// Match the actual host or a proper subdomain. A label alone must not turn
// an arbitrary URL into a branded link.
var profileHosts = map[string]string{
	"xiaohongshu": "xiaohongshu.com xhslink.com rednote.com",
	"douyin":      "douyin.com iesdouyin.com",
	"bilibili":    "bilibili.com b23.tv",
	"weibo":       "weibo.com weibo.cn",
	"zhihu":       "zhihu.com",
	"wechatmp":    "mp.weixin.qq.com",
	"kuaishou":    "kuaishou.com gifshow.com",
	"douban":      "douban.com doubanio.com",
	"netease":     "music.163.com 163cn.tv",
	"juejin":      "juejin.cn",
	"csdn":        "csdn.net",
	"gitee":       "gitee.com",
	"jike":        "okjike.com web.okjike.com",
	"sspai":       "sspai.com",
	"x":           "x.com twitter.com",
	"instagram":   "instagram.com",
	"youtube":     "youtube.com youtu.be",
	"github":      "github.com",
	"linkedin":    "linkedin.com",
	"facebook":    "facebook.com fb.com fb.me",
	"tiktok":      "tiktok.com",
	"telegram":    "t.me telegram.me",
	"whatsapp":    "wa.me whatsapp.com",
	"threads":     "threads.net threads.com",
	"discord":     "discord.com discord.gg",
	"bluesky":     "bsky.app",
	"reddit":      "reddit.com redd.it",
	"pinterest":   "pinterest.com pin.it",
	"medium":      "medium.com",
	"substack":    "substack.com",
	"twitch":      "twitch.tv",
	"dribbble":    "dribbble.com",
	"behance":     "behance.net",
	"spotify":     "spotify.com spotify.link",
	"line":        "line.me lin.ee",
	"patreon":     "patreon.com",
	"gitlab":      "gitlab.com",
	"website":     "*",
}

func validLink(l socialLink) bool {
	if utf8.RuneCountInString(l.Label) > 36 || len(l.Value) > 1024 || strings.ContainsAny(l.Value, "\\") || strings.IndexFunc(l.Value, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0 {
		return false
	}
	switch l.Platform {
	case "wechat", "qq":
		return accounts.MatchString(l.Value)
	case "email":
		return len(l.Value) <= 254 && addresses.MatchString(l.Value)
	}
	u, err := url.Parse(l.Value)
	if err != nil || !strings.HasPrefix(l.Value, "https://") || u.User != nil || u.Hostname() == "" || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range strings.Fields(profileHosts[l.Platform]) {
		if domain == "*" || host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

const jpegPrefix = "data:image/jpeg;base64,"

func validAvatar(s string) bool {
	if s == "" {
		return true
	}
	if len(s) > 48000 || !strings.HasPrefix(s, jpegPrefix) {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(s[len(jpegPrefix):])
	if err != nil {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width > 256 || cfg.Height > 256 || cfg.Height != cfg.Width {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(b))
	return err == nil
}

func (f *publicFields) validate() string {
	f.Name = strings.TrimSpace(f.Name)
	f.Bio = strings.TrimSpace(f.Bio)
	if f.Name == "" || utf8.RuneCountInString(f.Name) > 40 || utf8.RuneCountInString(f.Bio) > 160 {
		return "identity"
	}
	switch f.Theme {
	case "blue", "violet", "coral", "amber", "slate":
	default:
		return "theme"
	}
	if !validAvatar(f.Avatar) {
		return "avatar"
	}
	if len(f.Links) < 1 || len(f.Links) > 40 {
		return "links"
	}
	seen := make(map[string]bool)
	for i := range f.Links {
		l := &f.Links[i]
		l.Value = strings.TrimSpace(l.Value)
		l.Label = strings.TrimSpace(l.Label)
		if !validLink(*l) {
			return "link"
		}
		key := l.Platform + "\x00" + l.Value
		if seen[key] {
			return "duplicate"
		}
		seen[key] = true
	}
	return ""
}
