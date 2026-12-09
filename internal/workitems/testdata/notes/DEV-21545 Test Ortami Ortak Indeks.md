---
tags: [takip, devops, test-ortami, indexes]
---
# DEV-21545 · GCP test ortamları için ortak hot-inmemory-indexes

**Durum:** Ortak indeks `test-env-hot` namespace'inde kalıcı çalışıyor (DevOps kurdu, 26.11 ~15:00). Bütün takvimli loader'lar çalışmış.
**Sıradaki:** indekse dışarıdan erişim admin Indexes ekranının JSON uçlarıyla; MR !7994.
**Test ortamı:** `test-env-hot` (indeks) · doğrulama ortamı 2693
**Claude oturumu:** bu oturum

## Linkler
| Link | Ne işe yarıyor |
|---|---|
| [DEV-21545](https://jira.example.com/browse/DEV-21545) | DevOps maddesi (Devops Support Task, To Do), HOT-38017'ye relates |
| [test-hot-update #1736](https://jenkins.example.com/job/hot/job/test-hot-update/1736/) | 2693'ü yeni admin env'iyle güncelleyen build, SUCCESS |
| `~/projects/.claude/lessons/search-indexes-how-it-works.md` | indeks nasıl çalışır: kopyalar, cron'lar |
| `~/projects/.claude/skills/rancher-pod-debug/SKILL.md` | "İndeks servisi: ortak": adres, Redis |

## Test ortamında hangi servis nerede (2026-11-27 10:45)

**`test-env-hot` (ortak, kalıcı, DevOps):**
| Servis | Durum | Not |
|---|---|---|
| `hot-inmemory-indexes` | Running 2/2 | ortak MySQL'i okur |

## Açık konular
- DEV-21545 kabul kriteri 4 (VPN adresi) panel API kararıyla gereksiz kaldı; DevOps'a bildirilebilir.
- Feature ortamında `hot-inmemory-indexes` seçilmemeli.

## Gelişmeler
- **2026-11-27:** Panel API yerine admin'e taşındı (kullanıcı kararı).

İlgili: [[Takip Panosu]]
