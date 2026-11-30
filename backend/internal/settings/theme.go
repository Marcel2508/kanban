package settings

// Theming: app name, accent color and logo, configured by admins at runtime.
// Values live in app_settings; the logo file under DATA_DIR/branding/.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register decoders for DecodeConfig
	_ "image/png"
	"io"
	"kanban/internal/domain"
	"kanban/internal/httpx"
	"kanban/internal/store"
	"kanban/internal/textx"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	settingAppName = "theme.app_name"
	settingAccent  = "theme.accent"
	settingLogo    = "theme.logo_mime" // set ⇔ a logo file exists
	settingVersion = "theme.version"

	MaxLogoBytes     = 1 << 20 // logo file size limit
	MaxLogoDimension = 2048    // logo width/height limit (pixels)
	MaxAppNameRunes  = 40      // app name length limit
)

var accentRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var logoTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true}

// Theme is the public branding returned by GET /api/theme.
type Theme struct {
	AppName        string  `json:"app_name"`
	DefaultAppName string  `json:"default_app_name"`
	Accent         string  `json:"accent"` // "" = built-in default palette
	LogoURL        *string `json:"logo_url"`
	Version        string  `json:"version"`
}

// bumpThemeVersion changes the cache-busting version of the theme.
func bumpThemeVersion(q store.Querier) error {
	return Set(q, settingVersion, strconv.FormatInt(time.Now().UnixNano(), 36))
}

// AppName is the configured display name (admin override, else APP_NAME).
func (svc *Service) AppName() string {
	if n := svc.Get(settingAppName); n != "" {
		return n
	}
	return svc.cfg.AppName
}

// Accent is the custom accent color ("#rrggbb"), "" for the built-in palette.
func (svc *Service) Accent() string { return svc.Get(settingAccent) }

// Theme returns the current branding.
func (svc *Service) Theme() Theme {
	t := Theme{
		AppName:        svc.AppName(),
		DefaultAppName: svc.cfg.AppName,
		Accent:         svc.Get(settingAccent),
		Version:        svc.Get(settingVersion),
	}
	if t.Version == "" {
		t.Version = "0"
	}
	if svc.Get(settingLogo) != "" {
		u := "/api/theme/logo?v=" + t.Version
		t.LogoURL = &u
	}
	return t
}

// logoBlob is the name of the logo in the branding store.
const logoBlob = "logo"

// ---------- handlers ----------

// GetTheme serves GET /api/theme (public).
func (svc *Service) GetTheme(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-cache")
	httpx.WriteJSON(w, 200, svc.Theme())
	return nil
}

// UpdateTheme changes app name and accent color (admins).
func (svc *Service) UpdateTheme(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	var in struct {
		AppName *string `json:"app_name"`
		Accent  *string `json:"accent"`
	}
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	if in.AppName == nil && in.Accent == nil {
		return httpx.BadRequest("nothing to update")
	}
	tx, err := svc.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.AppName != nil {
		name := textx.CleanName(*in.AppName)
		if r := []rune(name); len(r) > MaxAppNameRunes {
			name = strings.TrimSpace(string(r[:MaxAppNameRunes]))
		}
		if name == svc.cfg.AppName {
			name = "" // same as the default → store nothing
		}
		if err := Set(tx, settingAppName, name); err != nil {
			return err
		}
	}
	if in.Accent != nil {
		acc := strings.TrimSpace(*in.Accent)
		if acc != "" && !accentRe.MatchString(acc) {
			return httpx.NewError(400, "invalid_color", "accent must be a hex color like #5a57d8")
		}
		if err := Set(tx, settingAccent, strings.ToLower(acc)); err != nil {
			return err
		}
	}
	if err := bumpThemeVersion(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, svc.Theme())
	return nil
}

// UploadLogo stores a PNG, JPEG or WebP logo after checking its bytes and dimensions (admins).
func (svc *Service) UploadLogo(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxLogoBytes+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		return httpx.BadRequest("multipart body expected")
	}
	var data []byte
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return logoUploadErr(err)
		}
		if part.FormName() != "file" {
			part.Close()
			continue
		}
		data, err = io.ReadAll(io.LimitReader(part, MaxLogoBytes+1))
		part.Close()
		if err != nil {
			return logoUploadErr(err)
		}
		break
	}
	if data == nil {
		return httpx.BadRequest("no file uploaded")
	}
	if len(data) > MaxLogoBytes {
		return httpx.NewError(413, "too_large", "logo exceeds 1 MB")
	}
	// Trust the bytes, not the client's Content-Type. SVG/HTML are never accepted.
	mt := http.DetectContentType(data)
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	if !logoTypes[mt] {
		return httpx.NewError(400, "invalid_image", "logo must be a PNG, JPEG or WebP image")
	}
	if mt != "image/webp" { // no stdlib decoder for WebP; the signature check above suffices
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return httpx.NewError(400, "invalid_image", "logo could not be decoded")
		}
		if cfg.Width > MaxLogoDimension || cfg.Height > MaxLogoDimension || cfg.Width < 1 || cfg.Height < 1 {
			return httpx.NewError(400, "invalid_image", fmt.Sprintf("logo must be at most %d×%d pixels", MaxLogoDimension, MaxLogoDimension))
		}
	}
	if _, err := svc.Branding.Replace(logoBlob, bytes.NewReader(data), MaxLogoBytes); err != nil {
		return err
	}
	if err := Set(svc.DB, settingLogo, mt); err != nil {
		return err
	}
	if err := bumpThemeVersion(svc.DB); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, svc.Theme())
	return nil
}

func logoUploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return httpx.NewError(413, "too_large", "logo exceeds 1 MB")
	}
	return httpx.BadRequest("invalid upload")
}

// DeleteLogo removes the logo (admins).
func (svc *Service) DeleteLogo(w http.ResponseWriter, r *http.Request, u *domain.User) error {
	_ = svc.Branding.Remove(logoBlob)
	if err := Set(svc.DB, settingLogo, ""); err != nil {
		return err
	}
	if err := bumpThemeVersion(svc.DB); err != nil {
		return err
	}
	httpx.WriteJSON(w, 200, svc.Theme())
	return nil
}

// ServeLogo serves the logo (public, sandboxed, cacheable per theme version).
func (svc *Service) ServeLogo(w http.ResponseWriter, r *http.Request) error {
	mt := svc.Get(settingLogo)
	if !logoTypes[mt] {
		return httpx.ErrNotFound
	}
	f, err := svc.Branding.Open(logoBlob)
	if err != nil {
		return httpx.ErrNotFound
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", mt)
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	if v := r.URL.Query().Get("v"); v != "" && v == svc.Get(settingVersion) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

// ServeManifest serves the web app manifest, so phones can add the app to the home screen
// and open it full screen. Name and colours follow the admin settings; the icons are static
// files of the frontend build (public/icons).
func (svc *Service) ServeManifest(w http.ResponseWriter, r *http.Request) error {
	name := svc.AppName()
	short := name
	if rs := []rune(short); len(rs) > 12 {
		short = string(rs[:12])
	}
	icon := func(src, size, purpose string) map[string]string {
		return map[string]string{"src": src, "sizes": size, "type": "image/png", "purpose": purpose}
	}
	w.Header().Set("Content-Type", "application/manifest+json")
	w.Header().Set("Cache-Control", "no-cache")
	return json.NewEncoder(w).Encode(map[string]any{
		"id":               "/",
		"name":             name,
		"short_name":       short,
		"start_url":        "/",
		"scope":            "/",
		"display":          "standalone",
		"background_color": "#f7f7f9",
		"theme_color":      "#f2f3f6",
		"icons": []map[string]string{
			icon("/icons/icon-192.png", "192x192", "any"),
			icon("/icons/icon-512.png", "512x512", "any"),
			icon("/icons/icon-maskable-512.png", "512x512", "maskable"),
		},
	})
}
