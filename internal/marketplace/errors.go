package marketplace

import (
	"errors"
	"fmt"
	"strings"
)

// Kurulum hataları. HTTP katmanı bunları durum kodlarına çevirir.
var (
	ErrUnknownInstall  = errors.New("kurulum isteği bulunamadı")
	ErrUnknownInstance = errors.New("kurulu paket bulunamadı")
	ErrNotPending      = errors.New("bu kurulum isteği artık beklemiyor")
	ErrPackageChanged  = errors.New("paket değişti, yeniden incele")
	// ErrInstanceChanged örnek klasöründeki onaylı dosyaların özetinin onaylanandan farklı olduğunu söyler (okuma hatası DEĞİL: o geçicidir).
	ErrInstanceChanged  = errors.New("kurulum klasörü değişti")
	ErrInvalidPackage   = errors.New("paket geçersiz")
	ErrNotInstallable   = errors.New("paket kurulamaz")
	ErrSecretParameter  = errors.New("gizli parametre bu yolla verilmez")
	ErrUnknownParameter = errors.New("bilinmeyen parametre")
	ErrBadParameter     = errors.New("parametre değeri geçersiz")
	ErrMissingParameter = errors.New("zorunlu parametre eksik")
	ErrRequirements     = errors.New("gereksinimler karşılanmıyor")
	ErrBusy             = errors.New("kurulum sürüyor")
	// ErrRestoreFailed güncelleme geri yüklemesinin başarısız olduğu (failed ve işaretli) örnekte güncelleme ve parametre değişikliğini reddeder: tek çıkış kaldırıp yeniden kurmaktır.
	ErrRestoreFailed = errors.New("Önceki sürüm geri yüklenemedi; paketi kaldırıp yeniden kurun")
	// ErrInstanceNotReady örnek hazır olmadığı için bağlantı bilgisi (package_env) verilemediğini söyler.
	ErrInstanceNotReady = errors.New("örnek hazır değil")
	ErrTooManyPending   = errors.New("çok fazla bekleyen kurulum isteği: önce bazılarını onayla ya da reddet")
)

// ProblemsError geçersiz paketin sorunlarını taşır.
type ProblemsError struct {
	Name     string
	Problems []Problem
}

func (e *ProblemsError) Error() string {
	parts := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		parts[i] = p.Error()
	}
	return fmt.Sprintf("%s: %s", ErrInvalidPackage, strings.Join(parts, "; "))
}
func (e *ProblemsError) Unwrap() error { return ErrInvalidPackage }

// RequirementError karşılanmayan gereksinimleri listeler.
type RequirementError struct{ Unmet []string }

func (e *RequirementError) Error() string {
	return fmt.Sprintf("%s: %s", ErrRequirements, strings.Join(e.Unmet, "; "))
}
func (e *RequirementError) Unwrap() error { return ErrRequirements }

// MissingParametersError eksik zorunlu parametrelerin adlarını taşır.
type MissingParametersError struct{ Names []string }

func (e *MissingParametersError) Error() string {
	return fmt.Sprintf("%s: %s", ErrMissingParameter, strings.Join(e.Names, ", "))
}
func (e *MissingParametersError) Unwrap() error { return ErrMissingParameter }
