package domain

import (
	"errors"
	"fmt"
	"time"
)

const (
	reviewsMax    = 200
	reviewMaxText = 300
)

// ReviewPostPrefix MR nöbetçisinin inceleme mesajının başıdır (skills/nobet review.py): "MR incelendi: hotel !8461".
const ReviewPostPrefix = "MR incelendi: "

// ErrReview geçersiz bir inceleme kaydıdır.
var ErrReview = errors.New("geçersiz inceleme listesi")

// Review kullanıcının onayını bekleyen bir MR'dır. Listeyi hot-review takibi yazar; onaylanan, birleşen ya da kapanan MR sonraki listede olmadığı için düşer.
type Review struct {
	URL    string `json:"url"`
	Ref    string `json:"ref"` // hotel!8461
	Title  string `json:"title"`
	Author string `json:"author,omitempty"`
	// SHA son commit'tir: kullanıcı baktıktan sonra yeni commit gelirse MR yeniden sorulur.
	SHA string `json:"sha"`
	// Score AI incelemesinin puanı, Note ön incelemenin tek cümlelik kanaatidir.
	Score     string `json:"score,omitempty"`
	Note      string `json:"note,omitempty"`
	Approvals int    `json:"approvals"`
	Conflict  bool   `json:"conflict,omitempty"`
	// Ready ön incelemenin onaylanabilir bulduğu, çakışması olmayan MR'dır.
	Ready bool `json:"ready,omitempty"`
	// At bu commit'in listeye girdiği, CheckedAt listenin son yazıldığı zamandır.
	At        time.Time `json:"at"`
	CheckedAt time.Time `json:"checked_at"`
}

// NormalizeReviews listeyi denetler ve tek satırlık alanları sadeleştirir. Adres panelde ve çentikte tıklanır: yalnız https kabul edilir.
func NormalizeReviews(list []Review) ([]Review, error) {
	if len(list) > reviewsMax {
		return nil, fmt.Errorf("%w: en çok %d MR", ErrReview, reviewsMax)
	}
	seen, out := map[string]bool{}, make([]Review, 0, len(list))
	for _, r := range list {
		for _, field := range []*string{&r.URL, &r.Ref, &r.Title, &r.Author, &r.SHA, &r.Score, &r.Note} {
			*field = shorten(*field, reviewMaxText)
		}
		if !httpsLink(r.URL) {
			return nil, fmt.Errorf("%w: adres https olmalı", ErrReview)
		}
		if r.Ref == "" || r.Title == "" || r.SHA == "" {
			return nil, fmt.Errorf("%w: ref, title ve sha gerekli", ErrReview)
		}
		if !seen[r.URL] {
			seen[r.URL] = true
			out = append(out, r)
		}
	}
	return out, nil
}
