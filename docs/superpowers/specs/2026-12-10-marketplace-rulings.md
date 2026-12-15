# Pazar yeri ve bağlayıcılar: verilen kararların kaydı

Bu belge, pazar yeri ve MCP bağlayıcıları planının (`docs/superpowers/plans/2026-12-10-marketplace.md`) yürütülmesi sırasında verilen bütün kararları tek yerde toplar. Kaynağı, planın defteri olan `.superpowers/sdd/2026-12-10-marketplace/progress.md` dosyasındaki "Ruling" kayıtlarıdır. Her karar görevine göre, verildiği sırayla listelenir ve üç satırdan oluşur: ne kararlaştırıldı, neden, yanlış çıkarsa bedeli. Doğrulama sonuçları ve dağıtım notları gibi karar olmayan adımlar dışarıda bırakıldı. Bedel satırı defterdeki maliyet metninden alındı; defterde yoksa kısa bir tahmin yazıldı ve "(tahmin)" ile işaretlendi.

Tasarımı 2026-12-10 tarihinde sen bana devrettin ("sana güveniyorum, başla"). Bu yüzden buradaki kararların çoğunu sana sormadan ben verdim, her birini gerekçesiyle ve yanlışsa neye mal olacağıyla birlikte yazdım. Belgenin amacı bunları sonradan gözden geçirebilmendir: bir karara katılmıyorsan bedel satırı, neyin değişeceğini söyler. Son bölüm, plan bittiği anda (`dcfe96b`) hâlâ açık olan sınırları ve sonraya bırakılan işleri kodla karşılaştırılmış hâliyle sıralar; sonradan düzeltilenler orada yoktur.

## M1.1 ve M1.2: paket biçimi, doğrulama, kaynaklar

**1. Compose ilkesi doğrulayıcıda**
- **Karar:** Compose dosyalarının güvenlik kuralları doğrulayıcıda uygulanır: yalnız loopback port, privileged ve host kipleri yok, `cap_add`, `devices` ve `docker.sock` yok, bağlama yalnız paketin içine ya da `permissions.filesystem` listesine.
- **Neden:** Kurulumdan sonra değil, paket yazılırken ve kurulmadan önce reddetmek en ucuz yerdir.
- **Yanlışsa bedeli:** Bazı meşru paketlerin `permissions.filesystem` yazması gerekir.

**2. Compose temiz ortamla çalışır**
- **Karar:** Compose yalnız paketin bildirdiği parametrelerle çalışır; ana makinenin ortam değişkenleri geçmez.
- **Neden:** Ana makinedeki bir sır, bir `${...}` başvurusuyla bir kapsayıcıya sızamasın.
- **Yanlışsa bedeli:** Ana makine ortamına dayanan bir tarif çalışmaz, parametre bildirmesi gerekir (tahmin).

**3. Gizli bağlantı çıktıları ajana maskeli, ajan `package_env` ile enjekte eder**
- **Karar:** Gizli bağlantı çıktıları ajanlara maskeli görünür; ajan gerçek değeri `package_env` enjeksiyonuyla run, save_command ve HTTP isteklerine verir. Gizli parametreler `generate: true` olabilir (Postgres `DB_PASSWORD`).
- **Neden:** Ajan sohbetine ve günlüğe ham sır girmesin, ama iş de yapılabilsin.
- **Yanlışsa bedeli:** Ham bağlantı dizgisine ihtiyaç duyan ajanlar enjeksiyon yolundan geçmek zorunda kalır.

**4. Yerleşik rozeti yalnız gömülü paketlere**
- **Karar:** "Yerleşik" rozeti yalnız ikiliye gömülü paketlere verilir ve diske açılan kopyanın özeti her yüklemede gömülüyle doğrulanır.
- **Neden:** Diskte değiştirilmiş bir kopya güvenilir görünmesin.
- **Yanlışsa bedeli:** Yok denecek kadar az; en kötü, geçerli bir kopya fazladan "geçersiz" sayılır (tahmin).

## M1.1 ve M1.2: düzeltme turları

**5. Düzeltme turu 2, M1.3'ten önce; compose izin listesi**
- **Karar:** Compose bir izin listesine bağlanır (servis ve üst düzey anahtarlar, yalnız bridge/local sürücüler, `name`, `secrets`, `configs` yok); ikinci bir YAML belgesi hatadır; ana makine yolları büyük/küçük harfe duyarsız, sembolik bağları çözülmüş, `/private` takma adları ve üst klasör denetimiyle karşılaştırılır; 3 numaralı küçük bulgu M1.3'e taşındı.
- **Neden:** Kara liste yerine izin listesi, bilinmeyen anahtarın sessizce geçmesini önler.
- **Yanlışsa bedeli:** İzin listesi meşru bir tarif anahtarını engelleyebilir; sonradan eklenebilir.

**6. Üst düzey `version:` kabul edilir ve yok sayılır**
- **Karar:** Compose dosyasındaki üst düzey `version:` anahtarı kabul edilir.
- **Neden:** Üçüncü taraf dosyalar taşır ve zararsızdır.
- **Yanlışsa bedeli:** Yok, çünkü Compose onu yok sayar.

**7. Yol ve anahtar sertleştirmeleri**
- **Karar:** Bağlama kaynaklarında ve `permissions.filesystem` içinde `$` reddedilir; ev klasörü altındaki kimlik bilgisi ve soket klasörleri ile `/var/lib/docker`, `/proc`, `/dev`, `/sys` her zaman yasak; uzun biçim volume türü bind/volume/tmpfs ile sınırlı; dize olmayan anahtarlar reddedilir; yollar sembolik bağ çözüldükten sonra karşılaştırılır; `agentshell/` yayıncısı yerleşiklere ayrılmıştır; `DOCKER_*` öneki ayrılmıştır.
- **Neden:** Gözden geçirmede bulunan atlatma yollarının hepsini tek turda kapatmak.
- **Yanlışsa bedeli:** Fazla sıkı bir kural meşru bir paketi reddeder; paket yazarı `permissions.filesystem` ile ya da adı değiştirerek çözer (tahmin).

## M1.3: kurulum hizmeti

**8. Enjeksiyon kalır, enjekte edilen sır günlükte maskelenir**
- **Karar:** `package_env` enjeksiyonu korunur; enjekte edilen gizli değerler (düz ve URL-kodlanmış hâlleriyle) Run günlüğü yazıcısında maskelenir. Spec bunun yalnız kazara sızmaya karşı olduğunu söyler.
- **Neden:** Aynı kullanıcı zaten 0600 `.env` dosyasını okuyabilir; tam koruma vaat etmek yanıltıcı olurdu.
- **Yanlışsa bedeli:** Düşman bir yerel ajan değeri kodlayıp çıkarabilir; kabul edilmiş bir sınır.

**9. Yolları temizle**
- **Karar:** Hata nedenlerinde örnek klasörü, `$HOME` ve soket yolu temizlenir.
- **Neden:** Ajanlara dönen iletide sunucu yolu olmasın.
- **Yanlışsa bedeli:** Hata iletisi biraz daha az bilgilendirici olur (tahmin).

**10. Onay eşzamansız olur**
- **Karar:** `approve` hemen `installing` döner; örnek başına kilit ve iptal edilebilir bağlam kullanılır; panel yoklar.
- **Neden:** Uzun süren imaj çekmesi HTTP isteğini asılı bırakmasın.
- **Yanlışsa bedeli:** M1.5'ten önce bir API şekli değişikliği; o aşamada ucuzdu.

**11. M1.3 küçük bulgularının kapsamı**
- **Karar:** PATH başa eklenir, başlatmada yeniden özet alınır, `requested_by` sunucuda çıkarılır, açılışta `installing` uzlaştırılır, manifestsiz kaldırma çalışır, `package_env` parmak izine girer, `ownedProject` kesin eşleşir; gerisi geliştiricinin takdirinde, her biri listelenerek.
- **Neden:** Küçük bulguları ayrı tur açmadan kapatmak.
- **Yanlışsa bedeli:** Takdire bırakılan bir madde yanlış seçilmiş olabilir; ayrıntı tur raporunda (tahmin).

**12. Maske tasarımı ve kilit kapsamı (düzeltme turu 2)**
- **Karar:** Maske yalnız uygun önek olan sonu tutar ve boşta boşaltma yapmaz (boşta boşaltma sırrı iki yazıya bölerdi); örnek kilidi `materialise` ve `startJob`'u kapsar; `verifyInstanceDir` yalnız onaylı dosya kümesini denetler; compose her zaman açık `-f` alır; 1-8 numaralı küçükler kabul, yalnız "maske kümesi Start'ta sabit" ve "home dışı yollar" ertelenebilir.
- **Neden:** Sırrın günlük yazımları arasında bölünmesi, hafif bir çıktı gecikmesinden daha kötüdür.
- **Yanlışsa bedeli:** Çıktı sırrın önekiyle bitiyorsa hafif bir çıktı gecikmesi.

## M1.4: ajan araçları

**13. HTTP aracında `{{OUTPUT}}` yer tutucuları**
- **Karar:** HTTP araçlarındaki `package_env`, çıktıları `{{OUTPUT}}` yer tutucuları olarak sunar; gönderim anında geçici bir haritaya çözülür; kayıtlı istekler ve geçmiş yer tutucuyu saklar; yanıtlar Run maskesinden geçer; kitaplık değişkeniyle çakışma hatadır.
- **Neden:** Sır hiçbir kalıcı kayda yazılmaz.
- **Yanlışsa bedeli:** Taşınması gereken tek bir yer tutucu sözdizimi.

**14. HTTP gönderimi yalnız kendi enjekte ettiği değerleri maskeler**
- **Karar:** Bir gönderim yalnız o gönderime enjekte edilen değerleri maskeler; JSON ve HTML ile kaçışlanmış biçimler ve kesme noktasındaki kısmi sır da maskelenir.
- **Neden:** İlgisiz gövdelerin yanlış maskelenmesini önlemek.
- **Yanlışsa bedeli:** Başka bir örneğin sırrını yankılayan bir yanıt maskesiz kalabilir, ama ajan o değeri zaten hiç görmemiştir.

## M1.5: panel

**15. Panel düzeltmeleri**
- **Karar:** `__proto__` simgesi `hasOwn` aramasıyla, hata sınırıyla ve sunucuda simge doğrulamasıyla kapatıldı; kopyalama ekranda göstermez; Send kaydedilmemiş `package_env`'i taşır; port ve birimler yapısal alanlardan insan diliyle yazılır; simge ucu `LimitReader`, özel `max-age` ve ETag kullanır; tek nesne araması; şerit bağlantısı `/w` önekini alır; hero olduğu gibi kalır.
- **Neden:** Gözden geçirmedeki bir Önemli ve sekiz küçük bulgunun hepsini aynı turda kapatmak.
- **Yanlışsa bedeli:** Küçük arayüz tercihleri; kolay değişir (tahmin).

## M2.1: bağlayıcılar daemon'da

**16. Bağlayıcı tasarımı**
- **Karar:** Bağlayıcılar daemon'da yaşar, örnek başına bir tane, bütün ajanlar paylaşır; köprü yalnız vekildir. Takma ad yetenek kimliğidir, çakışırsa `_<kısa kimliğin 4'ü>`; ad 64 karakter ve gerekirse özet eki. HTTP taşıması v1'de yalnız streamable (SSE geri dönüşü yok). Geri çekilme 1-30 sn; 10 dakikada 5 çöküş bağlayıcıyı devre dışı bırakır; yeniden başlarken çağrılar hızla reddedilir. Çağrı zaman aşımı 60 sn.
- **Neden:** Tek süreç, tek kimlik bilgisi, tek durum; ajan başına süreç çoğaltmaz.
- **Yanlışsa bedeli:** Yalnız SSE konuşan bir sunucu, geri dönüş eklenene dek bağlanamaz.

**17. M2.1 gözden geçirme kararları**
- **Karar:** Kurulum sayfasında mcp dalı; üst sınırlar: 8 MiB ileti, 20 sayfa, 500 araç, 4 KiB açıklama, 64 KiB şema, 1 MiB sonuç, tek uçuşlu ve geciktirilmiş `list_changed`; `Resume` devre dışı/başarısız kayıtları korur; her bağlanmadan önce yeniden özet; küçükler: ana makineler arası yönlendirme reddi, başlat/durdur kilidi, koşullu `OnStatus`, boruları kapat, 60 sn http ping, gizli varsayılanı reddet, `CallInfo` temizliği.
- **Neden:** Düşman ya da bozuk bir sunucunun belleği ve ajan bağlamını şişirmesini sınırlamak.
- **Yanlışsa bedeli:** Sınırlar sıkı kalırsa meşru büyük bir sunucu kırpılır; sayılar ayarlanabilir (tahmin).

## M2.2: köprü geçidi

**18. Araç gösterimi**
- **Karar:** `on_demand` her zaman `connector_search` (en çok 20, `truncated`) ve `connector_call` kaydeder; doğrudan araçlar `[takma ad]` önekiyle ve köprü başına 100 bütçeyle, taşan `on_demand`a düşer; tazelik daemon SSE `connectors_changed` olayı ve go-sdk `list_changed` ile 5 sn içinde.
- **Neden:** Ajan bağlamı yüzlerce araçla dolmasın.
- **Yanlışsa bedeli:** Doğrudan araç bütçesi az ya da çok gelebilir; ayarı kolay.

**19. Gözden geçirme kararları**
- **Karar:** 30 sn'lik sürümlü yoklama (titreşimli) ve süzülmüş, düşürmeyen abonelik; doğrudan açıklama sınırı 1 KiB, toplam doğrudan bütçe 256 KiB; denetim, sıfır genişlikli ve çift yönlü karakterler daemon önbelleğinde ayıklanır; önek `[alias bağlayıcısı, dış kaynak]` ve bir uyarı cümlesi; ayrılmış mcp kimlikleri; küçükler: çakışma korkuluğu, panik sonrası yeniden deneme, kilit altında G/Ç yok, anotasyonlar, çözme hatası `isError`, zamana göre sıra, arama yanıtı 256 KiB.
- **Neden:** Araç açıklaması ajan bağlamına giren dış metindir; boyutu ve karakter kümesi sınırlanmalı.
- **Yanlışsa bedeli:** Bütçeler fazla sıkıysa araç eksik görünür (tahmin).

## M2.3: olaylar ve onay

**20. Çağrı kaydı ve yazma onayı**
- **Karar:** `connector_calls` tablosu (bağlayıcı başına 1000), temizlenmiş özet (sırlar, anahtar deseni, 200 karakterlik dizeler, derinlik 6, 2 KiB); yazan araç bildirilmişse `write_approval` varsayılan açık; onay bekleme 120 sn, köprü 190 sn; onaylar yeniden başlatmada korunmaz; `checks` yazan araçları hedefleyemez.
- **Neden:** Yazan her aracı kullanıcıya sormak, sır sızıntısı ve yan etkiye karşı tek güvenlik ağıdır.
- **Yanlışsa bedeli:** Kullanıcı başında değilse 120 sn kısa kalabilir; ayarlanabilir.

**21. Onay görünümü ve sınırlar**
- **Karar:** Panel tam argümanları yalnız örnek sırları maskeli görür (en çok 64 KiB, fazlası reddedilir); `args_digest` onaya bağlıdır (uyuşmazlıkta 409); anahtar kuralı tam anahtar ya da sonek eşleşmesidir, alt dize değil, gizlenen alanlar etiketlenir ve `arg_bytes`, `hidden_fields`, `truncated_strings` bildirilir; 50 genel, çağıran başına 10, aynı istekler birleştirilir; küçükler: çözme/süre dolma durum makinesi, harita anahtarları ve base64/hex maskesi, "kendi" onaylar için köprü başına örnek kimliği, bilinmeyen takma ada 404, yazma hatası günlüğü, örneğe göre geçmiş, önbelleğe alınmış sırlar.
- **Neden:** Kullanıcı neyi onayladığını görmeli ve onaydan sonra argüman değişememeli.
- **Yanlışsa bedeli:** Panel ham ama sır olmayan argümanları gösterir; panel kullanıcının olduğu için kabul edilebilir.

**22. Birleştirme geri alındı, anahtar kuralı belirteçli**
- **Karar:** Aynı isteklerin birleştirilmesi kaldırıldı, her istek kendi onayını alır (önceki kararım yanlıştı: bir onay N çağrı çalıştırıyordu). Anahtar kuralı belirteçlidir (son belirteç kümede ya da son iki belirteç bileşik bir anahtar adı); köprü başına 10 (bilinmeyen kova 10) ve 50 genel sınır; `connector_id` için `ensureColumn`; sayısal sırlar tam görünümde maskelenir.
- **Neden:** `_key` soneki `issue_key`'i gizliyor, camelCase sırlar kaçıyordu; birleştirme onayın anlamını bozuyordu.
- **Yanlışsa bedeli:** Kural fazla gizlerse kullanıcı gerekli alanı göremez; fazla az gizlerse sır panelde görünür (tahmin).

## M2.5: referans bağlayıcılar

**23. İki yerleşik bağlayıcı**
- **Karar:** `agentshell/http-mcp` genel bir uzak bağlayıcıdır (URL, başlık, şema, `TOKEN` sırrı, `on_demand`, kimlik `remote`); `agentshell/notes`, ikiliye gömülü gizli bir alt komut olarak çalışan stdio bağlayıcıdır (doğrudan gösterim, `notes_add`/`notes_delete` yazan, `notes_list` denetimi), `os.Executable()` yoluna en küçük doğrulanmış mekanizmayla çözülür; M2.4 devir maddeleri eklendi.
- **Neden:** Hem uzak hem yerel yolu gerçek bir pakette kanıtlamak.
- **Yanlışsa bedeli:** Kabul edilen sınırlar: sabit `Authorization` başlığı (başlık adları şablonlanamaz) ve kurulum sayfasında başlık değeri önizlemesi yok.

## M3.1: ekip kayıt defterleri

**24. Kayıt defteri tasarımı**
- **Karar:** Kayıt defteri = git deposu + `index.yaml` (sıkı, 500 girdi). Kimlik doğrulama yalnız sistem git kimlik bilgileri (v1'de saklanan token yok). Git sertleştirmesi: yalnız https/ssh, temiz ortam, `GIT_ALLOW_PROTOCOL`, kanca yok, alt modül yok, derinlik 1, 100 MiB / 60 sn. Önbellek 1 saatte arka planda yenilenir, hatada son iyi önbellek kalır. Ekip paketleri doğrulanmış sayılır ama kayıt defteri anahtarı açık değilse, paket fs/exec izni istemiyorsa ve ayarsız sırrı yoksa kendiliğinden onaylanmaz. Kayıt defterini kaldırmak örnekleri tutar. M2.5 devir maddeleri eklendi.
- **Neden:** Token saklamak, depolanan sır yüzeyi açmak demektir; ekip paketleri yine de kullanıcı onayı ister.
- **Yanlışsa bedeli:** Kayıt defteri için token kimliği isteyen kullanıcılar sonraki sürümü bekler.

**25. Gözden geçirme kararları**
- **Karar:** Git filtreleri (deneyle doğrulandı): `GIT_ATTR_SOURCE` boş ağaca, `GIT_LFS_SKIP_SMUDGE`, boş lfs filtre yapılandırması, `GIT_CONFIG_GLOBAL=/dev/null` ve `NOSYSTEM` (yalnız `credential.helper` geçer), git >= 2.40 gerekir; yenileme `auto_approve`'u ezmez; kendiliğinden onay yalnız yerel süreç ve imajı olmayan (katalog, http mcp), tüm varsayılanlı, ayarsız sırrı olmayan paketlere; kullanıcıya dönük metinler dürüstleştirildi; küçükler: sabit ajan uyarıları, atomik takas ve artıklar, URL normalleştirme, kaynak kimliği = veritabanı kimliği, 10 bin dosya sınırı, geçici dosya yaşı.
- **Neden:** Depodaki bir dosya git filtresiyle kod çalıştırabiliyordu; kendiliğinden onay kapsamı dürüstçe dar tutulmalıydı.
- **Yanlışsa bedeli:** Daha az paket kendiliğinden onaylanır; sonradan gevşetilebilir.

**26. Yenileme sırasında boş liste yarışı (düzeltme turu 2)**
- **Karar:** Okuyucular bağlantıyı bir kez çözüp somut nesil klasörünü kullanır; süpürme canlı ve yeni değiştirilen nesli silmez. Kapı: `-count=200` ve `-race -count=50`.
- **Neden:** Standalone koşuda 2/30 oranında bir okuyucu boş liste görüyordu; kök neden yeniden adlandırma sırasında sembolik bağ üzerinden yol çözmeydi.
- **Yanlışsa bedeli:** Arama anlık boş ya da eksik görünür (tahmin).

**27. Gözden geçirmenin üç küçük bulgusu turda kapatıldı**
- **Karar:** Eski `team:<ad>` metni, git yardımcısı (`GIT_CEILING_DIRECTORIES`, yalnız başarılı sürüm denetimi önbelleğe, `exec` boyunca kilit yok, arayüzde yalnız `credential.helper` aktarıldığı satırı), `decided_by auto:<kayıt defteri kimliği>`.
- **Neden:** Ucuz ve aynı turda.
- **Yanlışsa bedeli:** Kabul edilen takas: yalnız global git ayarları artık uygulanmaz.

**28. ENOENT'te yeniden deneme yok**
- **Karar:** Önbelleği eksik bir kayıt defterinde aramada ~10 ms'lik yeniden deneme beklemesi M3.2'de ENOENT'te atlanır.
- **Neden:** Gereksiz gecikme.
- **Yanlışsa bedeli:** Yalnız 10 ms gecikme.

## M3.2: güncelleme

**29. Güncelleme modeli**
- **Karar:** Güncelleme, sürüm büyükse ya da eşit sürümde özet farklıysa sunulur; yalnız kullanıcı uygular ve hedef özete bağlıdır (uyuşmazlıkta 409); yeni kopya hazır olana dek eski kopya durur; kayıt defteri kendiliğinden onayı güncellemelere hiç uygulanmaz; elle geri alma yok.
- **Neden:** Güncelleme yeni kod demektir; onay yeni özet üzerinden verilmeli.
- **Yanlışsa bedeli:** Elle geri alma isteyen kullanıcı kaldırıp yeniden kurar (tahmin).

**30. Güncelleme düzeltme turu 1**
- **Karar:** Gizli parametrenin düz olması ve yazan araçların azaltılması/kaldırılması yetki artışı sayılır; `.bak` kaldırma ve iptalde silinir, öksüzler açılışta süpürülür; güncelleme-sürüyor işareti, kayıt hazır olana dek eski sürümde kalır ve `Reconcile` geri yükler; küçükler: compose/env/başlık için artış kapsamı ve compose metin farkı, kısmi kopya temizliği, `update_error` için sabit ajan metni, `Verify` takas yarışı denetimi, artışlarda onay kutusu, yetenek yeniden oluşturma notu.
- **Neden:** Güncelleme sırasında çöküş tek iyi kopyayı kaybettirmemeli; izin daralması da kullanıcının bilmesi gereken bir değişikliktir.
- **Yanlışsa bedeli:** Fazladan onay kutusu sürtünmesi (tahmin).

**31. Güncelleme düzeltme turu 2**
- **Karar:** Geri alma başarısız olursa işaret ve `.bak` kalır (süpürme tek iyi kopyayı silmesin); kurtarma kilit kapsamı, kaldırmadan sonra diriltme yok, hata metninde redaktör, daha fazla compose anahtarı ve Dockerfile metin farkı, başarı yazımı başarısızsa yedek kalır, eski boş `Files` tüm klasörü geri yükler.
- **Neden:** İkinci gözden geçirme, başarısız geri almanın işareti düşürüp tek iyi kopyayı süpürtebildiğini buldu.
- **Yanlışsa bedeli:** Kenar durumda veri kaybı; tur bunu kapatır (tahmin).

**32. Yetki artışı onayı yalnız arayüzde**
- **Karar:** Artış onay kutusu yalnız arayüzde kalır; sunucu bayrağı eklenmez.
- **Neden:** Gözden geçiren, yalnız panele açık ve özete bağlı bir uçta sunucu bayrağının ek sınır getirmediğini gösterdi.
- **Yanlışsa bedeli:** Sahte bir panel isteği; bu zaten ayrı bir kabul edilen sınıf.

**33. Güncelleme düzeltme turu 3**
- **Karar:** `failEarly` geri yükleme hatasına rağmen `.bak`'ı siliyordu: düzeltildi, bütün `.bak` silme noktaları denetlendi; küçükler: kaldırmada satır klasörden önce silinir, başarısız+işaretli örnekler için özel hata, K2 yalnız eksik bağlayıcıları yeniden oluşturur, K3 `status_reason` notu.
- **Neden:** Üçüncü gözden geçirmedeki bir Önemli bulgu.
- **Yanlışsa bedeli:** Önceki turdaki aynı sınıf veri kaybı riski.

**34. Dördüncü tur, commit öncesi**
- **Karar:** Kaldırmadan sonra `.env` içeren artık klasör başarı diye raporlanıyordu (3. turun gerilemesi): `.rm` olarak yeniden adlandır, hatada uyarı, açılışta `.rm`, öksüz `.bak` ve satırsız kısa klasörleri süpür (`Reconcile` `Serve`'den önce çalıştığı için güvenli); M2 `CapabilityID` ile eşleme; M3 `status_reason` yeniden ifadesi.
- **Neden:** Gerileme ve ucuz düzeltme.
- **Yanlışsa bedeli:** Beş turluk sınırın dördüncü turu; yanlışsa beşinci tur.

**35. K1-K4 M3.3'e park edildi**
- **Karar:** Satırsız klasör süpürmesi yalnız `.env`'i siler ve geri kalanı günlüğe yazar; test bekleme döngüsü zaman aşımında başarısız olur, bağlam iptalinde başarısız yazma atlanır; bilinmeyen yetenekli ve çökme sonrası öksüz bağlayıcı; süpürme günlüğü.
- **Neden:** Düzeltme döngüsü beş turun dördüncüsündeydi.
- **Yanlışsa bedeli:** Yalnız elle veritabanı değiştirildikten sonra bir kenar durumda veri kaybı.

## M3.3: Docker Hub ve MCP Registry

**36. Doğrulanmamış kaynak ilkeleri**
- **Karar:** Dış kaynaklar varsayılan kapalı (arama metni makineden yalnız kullanıcı açarsa çıkar); Docker Hub ham uygulaması özetle sabitlenir, yalnız 127.0.0.1 portları, bağlama ve ayrıcalık yok; mcpregistry eşleme sırası: streamable-http uzak, sonra npm, pypi, oci, sse kurulamaz; doğrulanmamış MCP `writes: ["*"]` ve `on_demand`; doğrulanmamış kaynaklar kendiliğinden onaylanmaz ve ayarı yoktur (API 400); `package_from_instance` yalnız Yerel'e yazar ve hiç kurmaz; M3.2 K1-K4 eklendi.
- **Neden:** Topluluk içeriği düşmandır; her adımda kullanıcı onayı şart.
- **Yanlışsa bedeli:** Her doğrulanmamış kurulum bir tıklama daha ister.

**37. Gözden geçirme kararları (tur 1)**
- **Karar:** Argüman enjeksiyonu: sıkı kimlik ve sürüm desenleri, `runtimeArguments` atılır, paket argümanları kimlikten sonra, başta tire yok; gizli görünen Docker Hub ENV'leri `.env`'de gizli parametre olur, `${KEY}` başvurusuyla, önizleme POST ile; ajana doğrulanmamış açıklama metni gitmez; küçükler: iş iptal sırası, kaynak kapalıyken onay bekler, form saklı bildirimden kurulur, uzak URL https ve özel olmayan, tek uçuş+tahliye+hız sınırı, `foreignConnectors` okuma hatası hiçbir şey silmez, değer yankısı yok, ortam kara listesi. Gözden geçirenin kabul edilen hükümleri: kurulumda sabitlenen PORTS/ENV kabul, ayrılmış önekler taklit edilemez.
- **Neden:** Üçüncü taraf bir değer komut satırına sızabiliyordu.
- **Yanlışsa bedeli:** PORTS/ENV kurulumdan sonra değiştirilemez; yeniden kurulum gerekir.

**38. Gözden geçirme kararları (tur 2)**
- **Karar:** Bağlayıcı Run'ının yeniden başlatılması `Command` dizgisini `sh -c` ile yeniden çalıştırıyordu (ana makine RCE yolu): `Argv` kalıcı, yalnız doğrudan exec, `restart_run` ve `promote_run` bağlayıcı Run'larında reddedilir, gösterim dizgisi kabuk-tırnaklı. Doğrulanmamış paketlerin ajan görünümünde varsayılan, seçenek, argüman ya da sabit ortam/başlık değeri yok. K1 ortam izin listesi + önek yasağı; K2 güncellemede DNS denetimi; K3 tek uçuş ertelemesi ve lider iptali; K4 URL kullanıcı bilgisi değerleri gizli sayılır. Kurulumdan sonra DNS yeniden bağlama kabul edilen bilinen sınırdır; bağlanma anı koruması ayrı iş.
- **Neden:** Bu bir kabuk komutu yürütme yoluydu.
- **Yanlışsa bedeli:** Kabul edilen sınırda: kurulumdan sonra DNS cevabını iç adrese çeviren bir saldırgan denetimden geçer.

**39. Küçük tur (commit öncesi)**
- **Karar:** K-a ortam kara listesi yalnız kayıt defteri stdio env'ine uygulanır, Docker Hub ENV yalnız ad desenine tabidir (işlevsel gerilemeydi); K-b bağlayıcı Run'ları için yeniden başlat/terfi düğmeleri gizlenir; K-c ajana dönen neden ve sorunlar sabit metin; K-d DNS hatası 422 döner. Tek uçuşun geç iptal kenarı park edildi; bağlayıcı Run'larından terfi etmiş kayıtlı komut sayısı (canlı veritabanında 0) salt okunur kontrol edildi.
- **Neden:** Gerilemeyi düzeltmek ve ajan metnini sabitlemek.
- **Yanlışsa bedeli:** Geç iptal kenarında en kötü bir fazladan yukarı akış isteği (tahmin).

**40. Dördüncü tur**
- **Karar:** K-e gizli ENV parametresi `ENV_<KEY>` adını alır (influxdb'nin `DOCKER_*` parolaları kurulabilsin); K-f güncelleme denetimindeki DNS hatası geçicidir, kuruluma uyumlu.
- **Neden:** Ayrılmış önek yüzünden bazı imajların parolası kurulamıyordu.
- **Yanlışsa bedeli:** Yok denecek kadar az (tahmin).

## M4a: yazım kiti

**41. Yazım araçlarının ilkeleri**
- **Karar:** Araçlar yerel kaynak köklerine kapatılır; süreç başlatan ya da bağlanan deneme çalıştırması paket özeti başına bir kez onay ister; deneme kurulumu projesini, portlarını ve birimlerini ad alanına alır, test bayrağı taşır, her durumda kaldırılır ve açılışta süpürülür; `pack` git çalıştırmaz ve paketin dışına yazmaz.
- **Neden:** Başka ekiplerin ajanları paket yazarken makineyi ve gerçek örnekleri bozmamalı.
- **Yanlışsa bedeli:** Bir deneme kalıntısı kalırsa kullanıcı elle temizler (tahmin).

**42. Gözden geçirme düzeltme turu 1**
- **Karar:** Ö1 TOCTOU: başta bir kez hazırla, hazırlanan özeti onayla, yalnız hazırlanan kopyadan çalıştır, port eşlemesinden sonra yeniden doğrula, uyuşmazlıkta reddet. Küçükler: reddedebilen bekleyen onay şeridi, 1 saatlik süre ve 50 sınır; yerelde bulunan imajla isteğe bağlı gerçek Docker E2E (çekme yok); deneme çalıştırmasından ajanlara araç açıklaması gitmez; deneme nesneleri bağlayıcı ve komut listelerinden gizlenir; deneme sırları çalışmadan sonra düşer; `package_test` eşzamansız, `wait` ve durum sorgusuyla.
- **Neden:** Onaylanan şey ile çalışan şey arasında pencere kalmamalı.
- **Yanlışsa bedeli:** Onay sonrası değişen bir paket çalışabilirdi; bu tur kapatır.

**43. M1-M6 küçüklerinin M4b'ye parkı**
- **Karar:** M1 hazırlanan kopyayı salt okunur yap ve deneme çalışma kopyasının özetini al; M2 deneme Run'larını listeden gizle; M3 hiç çalışmayan onaylı denemelerin sırlarını süre dolunca düş; M4 atomik kayıt; M5 `GetTest`/`WaitTest`'te TTL denetimi; M6 onay satırlarını buda, E2E Docker farkını etiketli nesnelerle sınırla.
- **Neden:** Hepsi küçük ve CLI turuyla aynı dosyalara dokunuyordu.
- **Yanlışsa bedeli:** Bir tur gecikme; hiçbiri güvenlik açığı değildi (tahmin).

## M4b: komut satırı ve belge

**44. CLI ve belge ilkeleri**
- **Karar:** CLI bir ajan istemcisidir ve hiçbir zaman onaylamaz; belge Türkçe yazılır ve doğrulayıcı ve şemaya karşı sınanır; M4a küçükleri M1-M6 dahil edildi.
- **Neden:** Onay yalnız panelde kalmalı; belge çürümemeli.
- **Yanlışsa bedeli:** Ajan istemcisinin onay uçlarına hiç erişememesi bazı betikleri yarım bırakır; kasıtlı.

**45. Düzeltme turu 1**
- **Karar:** I1 `--wait` bağlantıyı önce yazar; I2 `running` çıkış 5; I3 deneme Run'ları oluşturulurken işaretlenir ve Run ve geçmiş listelerinden süzülür; I4 belgeyi koda uydur: ana makine denetimi yalnız MCP Registry paketlerindedir, yerel ve ekip paketleri herhangi bir adresi kullanabilir çünkü kurulumu kullanıcı onaylar; I5 yazma döngüsü adımı düzeltilir, belge parametre sınaması güvenilir kurulabilirse eklenir; küçükler: Ctrl-C 130 ve zaman aşımı mesajı, belgedeki ortam listesi, onay 7 gün geçerli, katalog örneği tutarlı, yer tutucular etiketli.
- **Neden:** Gözden geçirme CLI'nin belgelenen davranışla uyuşmadığını gösterdi.
- **Yanlışsa bedeli:** Bir ekip paketi yerel servisleri hedefleyebilir; kullanıcı kurulumda adresi görür ve onaylar.

**46. Çıkış kodları genişletildi**
- **Karar:** 5 = deneme hâlâ sürüyor, 130 = Ctrl-C; M4b brifindeki 0-4 kümesine ek olarak kaydedildi.
- **Neden:** Çalışan bir denemeyi "geçti" saymak betikleri yanıltırdı.
- **Yanlışsa bedeli:** Betiklerin tanıması gereken iki kod daha (tahmin).

## Son gözden geçirme ve düzeltme dalgası

**47. Tek düzeltme dalgası**
- **Karar:** I1 doğrulanmamış örneklerde sabit metin ve araç açıklaması yok; I2 dış paketlerin başlatıcı ve yığın açıklaması sabit; I3 katalog `project` bloğu kullanıcı projesini asla yeniden adlandırmaz ya da ezmez, oluşturulan proje örneğe aittir ve kaldırmada silinir; I4 belgeyi tam özet güvencesine uydur, başlatıcı çalıştırma kapsam dışı (aynı kullanıcı müdahalesi); I5 `package_test` eşlenen portu port parametresine geçirir, örnek 3.3 düzeltilir ve sınanır; I6 kullanıcının eklediği yerel kaynaklar (API, arayüz, sınır); I7 süpürme için daemon başına geçici kök; küçükler: `tools.writes` doğrulaması, öteki küçükler, Playwright `dashboard.spec.ts:4` taban ve HEAD'de kontrol.
- **Neden:** Son gözden geçirme üç değişmezi bozan bulgu verdi (üçüncü taraf metin ajana gidiyor, kullanıcı projesi eziliyor, ortak /tmp'de süpürme).
- **Yanlışsa bedeli:** I4'te: yerel bir süreç, kurulumlar arasında kurulu bir compose dosyasını değiştirebilir.

**48. I5 sapması kabul edildi**
- **Karar:** Katalog komutları sabit port kalır, çünkü katalog şablon almaz; şablon eklemek bir özellik olur ve parametre değişince kataloğu yeniden uygulamayı gerektirir. Belgelendi.
- **Neden:** `${...}` kabuk komutunda kabuk değişkenidir; şablon bu anlamı bozar.
- **Yanlışsa bedeli:** Deneme kurulumundaki katalog başlatıcıları eşlenen porta değil sabit porta vurur.

**49. Playwright `dashboard.spec.ts:4` olduğu gibi bırakıldı**
- **Karar:** Test taban `459a6e8`'de ve HEAD'de aynı satırda kırmızı; pazar yerinden önce de kırıktı, dokunulmadı.
- **Neden:** Düzeltmek ilgisiz bir arayüz işine girmek olurdu.
- **Yanlışsa bedeli:** Kapıda kırmızı bir test kalır; gerçek bir gerilemeyi gizleyebilir (tahmin).

**50. Dalga önce işlenir, sonra dar bir ek tur**
- **Karar:** Düzeltme dalgası önce işlendi (net iyileştirme, `dba6a50`'de I3 kullanıcı projelerini yeniden adlandırıyordu), ardından "ikinci dalga yok" yönergesinden sapılarak dar bir ek tur açıldı: N1 dalganın getirdiği gerileme, N2 güvenlik sızıntısıydı.
- **Neden:** İkisi de kabul edilemezdi.
- **Yanlışsa bedeli:** Bir ek gözden geçirme turu.

**51. Ek turun kararları**
- **Karar:** N1 her katalog örneği kendi projesini alır, ad doluysa kısa kimlik eki; N2 doğrulanmamış araç şemaları desene uyan adlar ve tür yapısına indirilir; N3 günlükler süzülmez (program çıktısı), doğrulanmamış Run'lar için ajan görünümünde sabit uyarı öneki ve belgede bilinen sınır; küçükler: yerel kökte veri klasörü reddi ve kullanım anında yeniden denetim, spec'e "bağlayıcı çağrısı dönüm noktaları v1'de yok" satırı.
- **Neden:** N1 aynı paketin iki kez kurulmasını ve kurulu pakette `package_test`'i kırıyordu; N2 araç adı ve şemadaki metin ajana gidiyordu.
- **Yanlışsa bedeli:** N3'te: uyarı satırı bir süzgeç değildir, günlükteki talimat yine ajana ulaşır.

**52. Kalan dört küçük bulgunun park edilmesi**
- **Karar:** Son kontrolün (`review-final-r3.md`) dört küçük bulgusu v1 sonrası sertleştirme olarak park edildi (ayrıntı sonraki bölümde).
- **Neden:** Hepsi panelde görünen ya da program çıktısı yollarındaki dar yüzeyler.
- **Yanlışsa bedeli:** Küçük bir artık prompt enjeksiyonu yüzeyi, yalnız panelde görünen ya da program çıktısı yollarından.

## Bilinen sınırlar ve sonraya bırakılanlar

Aşağıdakilerin hepsi `dcfe96b`'de hâlâ açıktır; kodla ya da sonraki turların raporlarıyla karşılaştırıldı. Sonradan düzeltilenler (örneğin ana makine yolu korumasındaki `$HOME` bilinmiyorsa kurulumun reddi, kilit tablosunun büyümesi, deneme Run'ları, uzak adres denetimi) listede yoktur.

1. Compose üst düzey `version:` her yapıyı kabul eder, oysa Compose dize olmayanı reddeder (M1.1 parkı).
2. Gizli değer maskesi süreç `Start` edildiğinde sabitlenir: süreç başladıktan sonra yaratılan bir sır o süreçte maskelenmez.
3. Hata nedenlerinde `$HOME` ve örnek klasörü dışındaki yollar temizlenmez; dış kaynaklarda neden artık sabit metin olduğu için yalnız yerel ve ekip paketleri etkilenir.
4. Başlatıcı `up` Run'ının çalışma klasörü örnek klasörünü gösterir (kozmetik).
5. `dropLock` çevresinde küçük bir pencere kalır; yalnız kilit tablosu kaydını etkiler, durum kaybolmaz.
6. `aaaa` biçimli akışta maske tamponu büyüyebilir (çok düşük olasılık).
7. `SecretValuesFor` her HTTP gönderiminde diskten okur (yalnız performans).
8. Kesme noktasındaki 1-3 baytlık kuyruklar maskelenmez (`minMaskLen` 4, belgelenmiş takas).
9. Send katmanındaki `package_env` sunucuda yalnız ekleme yapar: kaydedilmemiş bir silme Send'e ulaşmaz (sır sorunu değil).
10. Köprü kimliği taklidine karşı panel yuvalarını ayırmak yapılmadı; panel koruması kimlik doğrulama değil CSRF korumasıdır, başlık taklit edebilen yerel bir süreç kapsam dışıdır.
11. `GET /api/marketplace/instances` kaynak taraması her örnek için çalışır; dış kaynaklı örnekte `updateCandidate` ağ çağrısı yapar (önbelleğe alınır ve hız sınırlıdır, yalnız performans).
12. Güncelleme özeti (digest) ajanlara görünür (zararsız kabul edildi).
13. Yetki artışı onay kutusu yalnız arayüzde zorunludur; sunucu bayrağı yoktur.
14. Tek uçuşun geç iptal kenarı fazladan bir yukarı akış isteğine mal olabilir.
15. Kurulumdan sonra DNS yeniden bağlama (rebinding) kapsam dışıdır; bağlanma anı koruması yok.
16. Docker Hub ham imajında PORTS ve ENV kurulumda compose'a gömülür; kurulumdan sonra değişmez.
17. Kayıt defteri kendiliğinden onayı yazan araçları hariç tutmaz (yazan araçlar çağrı başına onay ister).
18. Güncellemede elle geri alma yok; hata olursa önceki sürüm kendiliğinden geri yüklenir, kullanıcı isterse kaldırıp yeniden kurar.
19. Bağlayıcı yazma onayları yeniden başlatmada korunmaz (bekleyenler "çözülemez" olur).
20. Kayıt defteri kimlik doğrulaması yalnız sistem git kimlik bilgileridir; token yok ve yalnız global git ayarları artık uygulanmaz.
21. HTTP taşıması yalnız streamable; yalnız SSE konuşan MCP sunucuları bağlanamaz.
22. Başlatıcı çalıştırma (Başlat, `start_command`, `start_stack`) örnek klasöründeki dosyaları yeniden özet doğrulaması yapmadan çalıştırır; özet kurulumda, güncellemede, parametre değişiminde ve bağlayıcı bağlanışında doğrulanır.
23. Katalog komutlarındaki sabit portlar `package_test` tarafından eşlenmez ve parametreye bağlanamaz.
24. Kapsayıcının günlüğü ve sağlık çıktısı program çıktısıdır ve süzülmez; doğrulanmamış Run'larda ajan görünümüne yalnız sabit bir uyarı satırı konur.
25. Uyarı satırı geçmişteki `output_preview`, yığın görünümleri ve Run eylem yanıtlarında yoktur (son kontrolün küçük bulgusu 1).
26. Aynı kanonik kök yolunu birden çok proje paylaşabilir (son kontrol küçük bulgusu 2).
27. `/calls` ucu, tahmin edilen adla çağrılan gizlenmiş bir araç için `real_tool` gösterir (yalnız panel; son kontrol küçük bulgusu 3).
28. Desene uyan araç adları yine de cümle gibi okunabilir (son kontrol küçük bulgusu 4).
29. `ProjectHoldsObjects` Run ve denetim kayıtlarını saymaz; kasıtlı, aksi halde bir kez çalışmış her katalog projesi silinemezdi.
30. Kaldırma, örnek klasöründeki veriyi (ör. Notlar bağlayıcısının `notes.json`'u) "verileri de sil" sorusu olmadan siler; kaldırma penceresinde yalnız bir not vardır.
31. Katalog kurulum sayfası projenin kök klasörünü ve komutların `cwd`/ortam değerlerini göstermez.
32. Bağlayıcı çağrıları ajan oturumu dönüm noktası olarak kaydedilmez; çağrı yalnız çağıran etiketiyle örnek sayfasında görünür (spec'te "sonraya" satırı var).
33. Pazar yeri panelinin kullanıcı kılavuzu yazılmadı; `docs/log.md`'de tek satır var.
34. HTTP uçlarındaki İngilizce `"not found"` gövdeleri API'nin geri kalanıyla aynı biçimde bırakıldı.
35. Yazım kitinde onayın 7 gün geçerliliği yalnız budama sırasında uygulanır, aramada denetlenmez (onay aynı özete bağlı olduğundan sınırlı etki).
36. M4b küçük bulgusu: özet ve port sayaçları kozmetik olarak eksik.
37. Belge testlerinde biçim kayması riski (N5) açık; belge örnekleri ve `--param` tutarlılığı testle korunuyor ama yeni biçimler eklenirse test güncellenmeli.
38. Önceki sürümün `$TMPDIR/agentshell-authoring-*` artıkları yeni süpürmede taranmaz (tek seferlik ve zararsız).
39. Pazar yeri ile ilgisiz kararsız (flaky) test: çalışma zamanı `TestDockerOwn*` ailesi yük altında seyrek düşer (tek başına 20 tekrarda geçer). `TestBoard*` ve sohbet `TestExitIsSeenWhenAGrandchildHoldsStdout` gerçek hatalardı ve iş takibi görevlerinde düzeltildi.
40. Playwright `web/e2e/dashboard.spec.ts:4` pazar yerinden önce de kırmızıdır ve bu şekilde bırakıldı.
