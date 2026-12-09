---
tags: [takip, epic, wegsuite, canli]
---
# HOT-38017 · Otelde yatak tipi ve adedi seçimi (Wegsuite)

**Durum (2026-12-07, 18:00):** 🌐 **Canlıda.** Jira epik **UAT** (Done'u PM çeker). Prod doğrulama yorumu epikte ([515260](https://jira.example.com/browse/HOT-38017?focusedCommentId=515260)).
- **Prod sürümleri:** hot-core v16.10.0 · hot-admin v16.11.0 · search-core v13.27.x · gateway v13.9.13 · funnel v13.6.11 · next-js v3.8.0.
- **Arama:** 21 Wegsuite oteli taranınca 64 odanın 64'ünde yatak seçeneği var (önce 30'da 1).
  - Test maddeleri HOT-40970, HOT-41122 Done (07.12, kullanıcı talimatıyla).
- **Dış bağımlılık:** [WSU-1127](https://jira.example.com/browse/WSU-1127) (yatak adedi + çeviriler) Wegsuite'te Backlog.

**Önceki durum (2026-11-20, 14:00):** 🚀 **Ready to Deploy · Pazartesi prod deploy** (notlardaki durum). Jira **UAT**: QA "Test sonucu: PASS → UAT" yazdı ([yorum 481144](https://jira.example.com/browse/HOT-38017?focusedCommentId=481144)).
**Sıradaki:** Epik Done'unu PM çekecek; ilk müşteri seçimli prod rezervasyonunda admin "İstekte bulunulan oda tipi" sütunu kontrol edilecek.
**Jira epik önceliği:** Blocker (WSU-1128'i blokladığı için).
**Test ortamı:** stage (hot-core `v14.109.3-stage-php84.34`); test ortamı 2107 kullanılmadı
**Claude oturumu:** yok (Paperclip ajanı)

## Linkler
| Link | Ne işe yarıyor |
|---|---|
| [Jira HOT-38017](https://jira.example.com/browse/HOT-38017) | Epik, In Development. Alt görevler HOT-40968..40971 |
| [Paperclip HOT-395](https://paperclip.example.com/HOT/issues/HOT-395) | Kart **done** ama test kararı yok |
| [hotel !7841](https://git.example.com/EnuygunCom/hotel/-/merge_requests/7841) · [next-js !1020](https://git.example.com/EnuygunCom/hotel-next-js/-/merge_requests/1020) · [gateway !427](https://git.example.com/hotel/gateway/-/merge_requests/427) | Kod. Hepsi `feature/HOT-38017-yatak-secimi` → master |
| Test ortamı [2107](https://2107.gcp.enuygun.dev/handbook/) | hot-core build'i npm 401 ile düşmüştü |
| `~/projects/.claude/lessons/search-indexes-how-it-works.md` | indeks nasıl çalışır |
| PB-180 | Ödeme tarafında 2 taksit tanımı; doğrulanmadı |

## Dikkat
- Stage tag'leri yalnız bu işi taşımıyor: deploy diğer işleri de götürür.
- `stage-paperclip`'te `GuestBadges.tsx` / `guestBadges.ts` büyük-küçük harf çakışması var.

## Stage çıkışı (2026-11-18)
Developer ajanı merge ve tag'leri yaptı; GitLab'da doğrulandı.
| Repo | Branch | Tag |
|---|---|---|
| hotel (hot-core) | `stage-php84` | **v14.109.3-stage-php84.7** |
| hotel-next-js | `stage` | v2.27.66-stage |

## Gelişmeler
- **2026-12-07 18:00:** Prod doğrulandı (yukarıda). Epik In Development → UAT.
- **2026-11-20 14:00:** Kullanıcı: test geçti, pazartesi deploy.

İlgili: [[Takip Panosu]] · [[Stage Paperclip Tagleri 2026-11-13]]
