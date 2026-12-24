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
	questionMaxSay     = 300
)

// LoungeQuestion mesajı kullanıcının düğmeyle ya da yazarak cevapladığı bir karta çevirir. Cevap yalnız soran sohbete gider.
type LoungeQuestion struct {
	Options []string `json:"options"`
	Status  string   `json:"status"`
	Answer  string   `json:"answer,omitempty"`
	// SayInChat doluysa ilk düğmenin onayı yalnız kullanıcının bu cümleyi sohbete kendisi göndermesiyle geçerlidir: Claude Code'un otomatik izin kontrolü
	// Meydan'dan ulaşan cevabı kullanıcının izni saymaz. Panel cümleyi kopyalar ve sohbeti açar, cevabı iletmez.
	SayInChat string `json:"say_in_chat,omitempty"`
}

// CleanSayInChat sohbete gönderilecek cümleyi düzeltir ve denetler. Tek satırdır ki kullanıcı kartta tamamını görsün; komut olamaz.
func CleanSayInChat(text string) (string, error) {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) > questionMaxSay {
		return "", errors.New("say_in_chat en çok 300 karakter olabilir")
	}
	if strings.HasPrefix(text, "/") || strings.HasPrefix(text, "!") || strings.HasPrefix(text, "#") {
		return "", errors.New("say_in_chat bir cümle olmalı, komut olamaz")
	}
	return text, nil
}

// SaidInChat kullanıcının sohbete yazdığı metnin kartın istediği cümleyi içerip içermediğini söyler.
func (q LoungeQuestion) SaidInChat(prompt string) bool {
	return q.SayInChat != "" && strings.Contains(similarNormal(prompt), similarNormal(q.SayInChat))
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
