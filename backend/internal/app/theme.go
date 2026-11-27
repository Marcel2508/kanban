package app

// Theming: app name, accent color and logo, configured by admins at runtime.
// Values live in app_settings; the logo file under DATA_DIR/branding/.

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // register decoders for DecodeConfig
	_ "image/png"
	"io"
	"kanban/internal/store"
	"net/http"
	"os"
	"path/filepath"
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

	maxLogoBytes     = 1 << 20
	maxLogoDimension = 2048
	maxAppNameRunes  = 40
)

var accentRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

var logoTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/webp": true}

type Theme struct {
	AppName        string  `json:"app_name"`
	DefaultAppName string  `json:"default_app_name"`
	Accent         string  `json:"accent"` // "" = built-in default palette
	LogoURL        *string `json:"logo_url"`
	Version        string  `json:"version"`
}

func bumpThemeVersion(q store.Querier) error {
	return settingSet(q, settingVersion, strconv.FormatInt(time.Now().UnixNano(), 36))
}

// appName is the configured display name (admin override, else APP_NAME).
func (a *App) appName() string {
	if n := a.settingGet(settingAppName); n != "" {
		return n
	}
	return a.cfg.AppName
}

func (a *App) theme() Theme {
	t := Theme{
		AppName:        a.appName(),
		DefaultAppName: a.cfg.AppName,
		Accent:         a.settingGet(settingAccent),
		Version:        a.settingGet(settingVersion),
	}
	if t.Version == "" {
		t.Version = "0"
	}
	if a.settingGet(settingLogo) != "" {
		u := "/api/theme/logo?v=" + t.Version
		t.LogoURL = &u
	}
	return t
}

func (a *App) logoPath() string { return filepath.Join(a.cfg.DataDir, "branding", "logo") }

// ---------- handlers ----------

func (a *App) getTheme(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "no-cache")
	writeJSON(w, 200, a.theme())
	return nil
}

func (a *App) updateTheme(w http.ResponseWriter, r *http.Request, u *User) error {
	var in struct {
		AppName *string `json:"app_name"`
		Accent  *string `json:"accent"`
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	if in.AppName == nil && in.Accent == nil {
		return badRequest("nothing to update")
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if in.AppName != nil {
		name := cleanName(*in.AppName)
		if r := []rune(name); len(r) > maxAppNameRunes {
			name = strings.TrimSpace(string(r[:maxAppNameRunes]))
		}
		if name == a.cfg.AppName {
			name = "" // same as the default → store nothing
		}
		if err := settingSet(tx, settingAppName, name); err != nil {
			return err
		}
	}
	if in.Accent != nil {
		acc := strings.TrimSpace(*in.Accent)
		if acc != "" && !accentRe.MatchString(acc) {
			return errStatus(400, "invalid_color", "accent must be a hex color like #5a57d8")
		}
		if err := settingSet(tx, settingAccent, strings.ToLower(acc)); err != nil {
			return err
		}
	}
	if err := bumpThemeVersion(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	writeJSON(w, 200, a.theme())
	return nil
}

func (a *App) uploadLogo(w http.ResponseWriter, r *http.Request, u *User) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxLogoBytes+64<<10)
	mr, err := r.MultipartReader()
	if err != nil {
		return badRequest("multipart body expected")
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
		data, err = io.ReadAll(io.LimitReader(part, maxLogoBytes+1))
		part.Close()
		if err != nil {
			return logoUploadErr(err)
		}
		break
	}
	if data == nil {
		return badRequest("no file uploaded")
	}
	if len(data) > maxLogoBytes {
		return errStatus(413, "too_large", "logo exceeds 1 MB")
	}
	// Trust the bytes, not the client's Content-Type. SVG/HTML are never accepted.
	mt := http.DetectContentType(data)
	if i := strings.IndexByte(mt, ';'); i >= 0 {
		mt = mt[:i]
	}
	if !logoTypes[mt] {
		return errStatus(400, "invalid_image", "logo must be a PNG, JPEG or WebP image")
	}
	if mt != "image/webp" { // no stdlib decoder for WebP; the signature check above suffices
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			return errStatus(400, "invalid_image", "logo could not be decoded")
		}
		if cfg.Width > maxLogoDimension || cfg.Height > maxLogoDimension || cfg.Width < 1 || cfg.Height < 1 {
			return errStatus(400, "invalid_image", fmt.Sprintf("logo must be at most %d×%d pixels", maxLogoDimension, maxLogoDimension))
		}
	}
	dir := filepath.Dir(a.logoPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "logo-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), a.logoPath()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := settingSet(a.db, settingLogo, mt); err != nil {
		return err
	}
	if err := bumpThemeVersion(a.db); err != nil {
		return err
	}
	writeJSON(w, 200, a.theme())
	return nil
}

func logoUploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return errStatus(413, "too_large", "logo exceeds 1 MB")
	}
	return badRequest("invalid upload")
}

func (a *App) deleteLogo(w http.ResponseWriter, r *http.Request, u *User) error {
	_ = os.Remove(a.logoPath())
	if err := settingSet(a.db, settingLogo, ""); err != nil {
		return err
	}
	if err := bumpThemeVersion(a.db); err != nil {
		return err
	}
	writeJSON(w, 200, a.theme())
	return nil
}

func (a *App) serveLogo(w http.ResponseWriter, r *http.Request) error {
	mt := a.settingGet(settingLogo)
	if !logoTypes[mt] {
		return errNotFound
	}
	f, err := os.Open(a.logoPath())
	if err != nil {
		return errNotFound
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
	if v := r.URL.Query().Get("v"); v != "" && v == a.settingGet(settingVersion) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}
