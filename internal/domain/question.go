package domain

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

// Soru kartının durumları: cevap bekliyor, kullanıcı cevapladı, soran ajan geri çekti.
const (
	QuestionOpen      = "open"
	QuestionAnswered  = "answered"
	QuestionWithdrawn = "withdrawn"
)

const (
	questionMaxOptions = 4
	questionMaxOption  = 40
)

// LoungeQuestion mesajı kullanıcının düğmeyle ya da yazarak cevapladığı bir karta çevirir. Cevap yalnız soran sohbete gider.
type LoungeQuestion struct {
	Options []string `json:"options"`
	Status  string   `json:"status"`
	Answer  string   `json:"answer,omitempty"`
}

// CleanQuestionOptions düğme metinlerini düzeltir ve denetler.
func CleanQuestionOptions(options []string) ([]string, error) {
	var out []string
	for _, option := range options {
		option = strings.Join(strings.Fields(option), " ")
		if option == "" || slices.Contains(out, option) {
			continue
		}
		if utf8.RuneCountInString(option) > questionMaxOption {
			return nil, errors.New("her seçenek en çok 40 karakter olabilir; ayrıntıyı soruya yaz")
		}
		out = append(out, option)
	}
	if len(out) == 0 || len(out) > questionMaxOptions {
		return nil, errors.New("options 1-4 farklı düğme metni olmalı")
	}
	return out, nil
}
