import { expect, test } from '@playwright/test'

const nav = (page: import('@playwright/test').Page) => page.getByRole('navigation', { name: 'Main navigation' })

test('installs the built-in Redis from Keşfet, approves it, sees it ready and uninstalls it', async ({ page }) => {
  await page.goto('/')
  await nav(page).getByRole('button', { name: 'Keşfet', exact: true }).click()
  await expect(page).toHaveURL(/\/marketplace$/)
  await expect(page.getByTestId('marketplace-grid')).toBeVisible()
  await page.getByTestId('marketplace-search').fill('redis')
  await page.getByTestId('package-card-agentshell/redis').click()
  await expect(page.getByTestId('package-title')).toHaveText('Redis')
  await page.getByTestId('package-install').click()

  // Kurulum sayfası: ne çalışacağı, izinler ve gereksinim durumu; kurulum Onayla'ya kadar başlamaz.
  await expect(page).toHaveURL(/\/marketplace\/installs\/pi_demo_/)
  await expect(page.getByTestId('install-image')).toContainText('redis:7.4.1-alpine')
  await expect(page.getByTestId('install-port')).toContainText('Yalnız bu makineden · port kurulumda atanır → 6379')
  await expect(page.getByTestId('install-requirements')).toContainText('Docker')
  await expect(page.getByTestId('install-requester')).toContainText('Panel')
  await expect(page.getByTestId('install-result')).toHaveCount(0)
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'installing')
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await page.getByTestId('install-open-instance').click()

  // Örnek sayfası: bağlantı çıktıları ve oluşturulan nesneler.
  await expect(page).toHaveURL(/\/marketplace\/installed\/pk_demo_/)
  await expect(page.getByTestId('instance-status')).toHaveText('Hazır')
  await expect(page.getByTestId('output-value-REDIS_URL')).toContainText('redis://127.0.0.1:')
  await expect(page.getByTestId('object-launcher')).toBeVisible()

  // Kurulu listesi.
  await nav(page).getByRole('button', { name: 'Kurulu', exact: true }).click()
  await expect(page.locator('[data-testid^="installed-row-"]')).toHaveCount(1)
  await page.locator('[data-testid^="installed-row-"]').click()

  // Kaldır: onay penceresi, "verileri de sil" kapalı başlar.
  await page.getByTestId('uninstall-open').click()
  await expect(page.getByTestId('uninstall-volumes')).not.toBeChecked()
  await page.getByTestId('uninstall-confirm').click()
  await expect(page.getByTestId('instance-removed')).toBeVisible()
  await page.getByTestId('removed-back').click()
  await expect(page.getByTestId('installed-empty')).toBeVisible()
})

test('a secret parameter is typed on the install sheet and the value is masked on the instance page until revealed', async ({ page }) => {
  await page.goto('/marketplace')
  await page.getByTestId('package-card-acme/echo-api').click()
  await page.getByTestId('package-install').click()
  await expect(page.getByTestId('install-approve')).toBeDisabled()
  const token = page.getByTestId('param-input-API_TOKEN')
  await expect(token).toHaveAttribute('type', 'password')
  await token.fill('e2e-gizli-deger')
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await expect(token).toHaveValue('')
  await page.getByTestId('install-open-instance').click()
  await expect(page.getByTestId('output-value-API_TOKEN')).toHaveText('•••')
  await page.getByTestId('connection-reveal').click()
  await expect(page.getByTestId('output-value-API_TOKEN')).toHaveText('e2e-gizli-deger')
})

test('an agent request waits on the Agents page and opens its install sheet', async ({ page }) => {
  await page.goto('/?agent_install=agentshell/postgres')
  await expect(nav(page).getByTestId('marketplace-pending-count')).toHaveText('1')
  await nav(page).getByRole('button', { name: 'Agents', exact: true }).click()
  await expect(page.getByTestId('agents-subline')).toContainText("2'yi seni bekliyor")
  await page.getByTestId('pending-install-pi_demo_agent').click()
  await expect(page).toHaveURL(/\/marketplace\/installs\/pi_demo_agent$/)
  await expect(page.getByTestId('install-requester')).toContainText('Ajan: Claude Code')
  await expect(page.getByTestId('param-input-DB_NAME')).toHaveValue('orders')
  await expect(page.getByTestId('param-input-DB_PASSWORD')).toBeDisabled()
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await expect(nav(page).getByTestId('marketplace-pending-count')).toHaveCount(0)
})

test('Kaynaklar lists the built-in and local sources and a changed package is reported', async ({ page }) => {
  await page.goto('/marketplace')
  await nav(page).getByRole('button', { name: 'Kaynaklar', exact: true }).click()
  await expect(page.getByTestId('source-builtin')).toContainText('Yerleşik')
  await expect(page.getByTestId('source-roots-local')).toContainText('/.agentshell/packages')
  await page.goto('/marketplace/packages/local/acme/changed')
  await page.getByTestId('package-install').click()
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-error')).toContainText('Paket değişti, yeniden incele.')
})

test('the HTTP editor treats package outputs as known variables and keeps {{NAME}} in previews', async ({ page }) => {
  await page.goto('/marketplace/packages/builtin/agentshell/redis')
  await page.getByTestId('package-install').click()
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })

  await nav(page).getByRole('button', { name: 'HTTP', exact: true }).click()
  await page.getByTestId('http-request-http-health').click()
  const url = page.getByTestId('http-request-url')
  await url.fill('{{REDIS_URL}}/ping')
  // Paket seçilmediyse değişken tanımsızdır.
  await expect(page.locator('.http-var[data-var="REDIS_URL"]').first()).toHaveAttribute('data-missing', '1')
  await page.getByTestId('http-tab-settings').click()
  await page.locator('[data-testid^="http-package-env-pk_"] input').check()
  await expect(page.locator('.http-var[data-var="REDIS_URL"]').first()).toHaveAttribute('data-missing', '0')
  await expect(page.getByTestId('http-url-preview')).toHaveText('{{REDIS_URL}}/ping')
  await expect(page.getByTestId('http-package-env')).toContainText('{{REDIS_URL}}')
})

// Ajan çağrısını taklit eden demo kancası (yalnız demo kipinde bulunur).
type DemoWindow = Window & { __agentshellDemo: { callConnector: (tool: string, args?: Record<string, unknown>) => Promise<unknown>; disableConnector: (alias: string) => void } }
const agentCall = (page: import('@playwright/test').Page, tool: string, args: Record<string, unknown>) => page.evaluate(([name, input]) => { void (window as unknown as DemoWindow).__agentshellDemo.callConnector(name as string, input as Record<string, unknown>) }, [tool, args] as const)

test('installs a demo MCP connector, approves one write call and denies another, and the Agents page waits on the approval', async ({ page }) => {
  await page.goto('/marketplace')
  await page.getByTestId('package-card-acme/issue-tracker').click()
  await page.getByTestId('package-install').click()
  await expect(page.getByTestId('install-connector-command')).toHaveText('node server.js')
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await page.getByTestId('install-open-instance').click()

  // Bağlayıcı bölümleri: başlık, araçlar (yazan araç rozetli), ayarlar ve boş çağrı kaydı.
  await expect(page.getByTestId('connector-alias')).toHaveText('issues')
  await expect(page.getByTestId('connector-transport')).toHaveText('stdio')
  await expect(page.getByTestId('connector-status')).toHaveText('Hazır')
  await expect(page.getByTestId('connector-note')).toContainText('izin listesi dışında')
  await expect(page.locator('[data-testid^="tool-issues__"]')).toHaveCount(4)
  await expect(page.getByTestId('tool-writes-issues__create_issue')).toHaveText('Yazar')
  await page.getByTestId('connector-tools-search').fill('close')
  await expect(page.getByTestId('tool-issues__close_issue')).toBeVisible()
  await expect(page.getByTestId('tool-issues__get_issue')).toHaveCount(0)
  await page.getByTestId('connector-tools-search').fill('')
  await expect(page.getByTestId('connector-write-approval')).toBeChecked()
  await expect(page.getByTestId('connector-calls-empty')).toBeVisible()

  // Okuma çağrısı onay istemez: kayıt doğrudan eklenir.
  await agentCall(page, 'issues__search_issues', { q: 'açık' })
  await expect(page.locator('[data-testid^="call-row-"]')).toHaveCount(1)
  await expect(page.getByTestId('connector-approvals')).toHaveCount(0)

  // Yazan çağrı onay açar; kenar çubuğu ve Agents sayfası bekleyeni sayar.
  await agentCall(page, 'issues__create_issue', { title: 'E2E kaydı', api_token: 'e2e-gizli-deger' })
  const card = page.locator('[data-testid^="approval-ca_demo_"][data-state="pending"]')
  await expect(card).toHaveCount(1)
  await expect(card.locator('pre')).toContainText('E2E kaydı')
  await expect(card.locator('[data-testid^="approval-countdown-"]')).toContainText('Kalan süre 1:')
  await expect(page.getByTestId('marketplace-approval-count')).toHaveText('1')
  await nav(page).getByRole('button', { name: 'Agents', exact: true }).click()
  // Demoda bir ajan zaten seni bekliyor; bağlayıcı onayı onu 2'ye çıkarır.
  await expect(page.getByTestId('agents-subline')).toContainText("2'yi seni bekliyor")
  await expect(page.getByTestId('agents-pending-approvals')).toContainText('Onay bekleyen bağlayıcı çağrıları · 1')
  await page.locator('[data-testid^="pending-approval-"]').click()
  await expect(page).toHaveURL(/\/marketplace\/installed\/pk_demo_\d+\/approvals\/ca_demo_1$/)
  await expect(page.getByTestId('approval-ca_demo_1')).toBeVisible()

  // Onayla: kart kapanır ve çağrı satırı eklenir; gizli alan kayıtta gizlidir.
  await page.getByTestId('approval-approve-ca_demo_1').click()
  await expect(page.getByTestId('approval-ca_demo_1')).toHaveCount(0)
  const created = page.locator('[data-testid^="call-row-"]').filter({ hasText: 'issues__create_issue' })
  await expect(created).toHaveCount(1)
  await expect(created).toContainText('Tamam')
  await expect(created.locator('[data-testid^="call-hidden-"]')).toHaveText('1 alan gizli')
  await expect(page.locator('body')).not.toContainText('e2e-gizli-deger')
  await expect(page.getByTestId('marketplace-approval-count')).toHaveCount(0)

  // Reddet: çağrı Reddedildi olarak kaydedilir.
  await agentCall(page, 'issues__close_issue', { id: 7 })
  await expect(page.getByTestId('approval-ca_demo_2')).toBeVisible()
  await page.getByTestId('approval-deny-ca_demo_2').click()
  await expect(page.getByTestId('approval-ca_demo_2')).toHaveCount(0)
  await expect(page.locator('[data-testid^="call-row-"]').filter({ hasText: 'issues__close_issue' })).toContainText('Reddedildi')

  // Onay ayarı kapanınca yazan araç sormadan çalışır.
  await page.getByTestId('connector-write-approval').uncheck()
  await expect(page.getByTestId('connector-write-approval-off')).toBeVisible()
  await agentCall(page, 'issues__close_issue', { id: 8 })
  await expect(page.locator('[data-testid^="call-row-"]').filter({ hasText: 'issues__close_issue' })).toHaveCount(2)
  await expect(page.getByTestId('connector-approvals')).toHaveCount(0)
})

test('a crashed connector shows its reason and the enable button brings it back', async ({ page }) => {
  await page.goto('/marketplace')
  await page.getByTestId('package-card-acme/issue-tracker').click()
  await page.getByTestId('package-install').click()
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await page.getByTestId('install-open-instance').click()
  await expect(page.getByTestId('connector-status')).toHaveText('Hazır')
  await page.evaluate(() => (window as unknown as DemoWindow).__agentshellDemo.disableConnector('issues'))
  await expect(page.getByTestId('connector-status')).toHaveText('Devre dışı')
  await expect(page.getByTestId('connector-reason')).toContainText('art arda çöktü')
  await page.getByTestId('connector-enable').click()
  await expect(page.getByTestId('connector-status')).toHaveText('Hazır', { timeout: 4000 })
  await expect(page.getByTestId('connector-enable')).toHaveCount(0)
})

test('adds a demo team registry from Kaynaklar, finds its package with the team badge, installs with and without auto-approve, and removes the registry', async ({ page }) => {
  await page.goto('/marketplace')
  await nav(page).getByRole('button', { name: 'Kaynaklar', exact: true }).click()
  await expect(page.getByTestId('registries-empty')).toBeVisible()
  // Güvensiz adres önizlemede reddedilir; geçerli adres çalışacak komutu gösterir.
  await page.getByTestId('registry-url').fill('file:///tmp/depo')
  await expect(page.getByTestId('registry-preview-error')).toBeVisible()
  await expect(page.getByTestId('registry-add')).toBeDisabled()
  await page.getByTestId('registry-url').fill('https://git.sirket.example/hotel/enuygun-hotel-registry.git')
  await page.getByTestId('registry-ref').fill('main')
  await expect(page.getByTestId('registry-command')).toContainText('--branch=main -- https://git.sirket.example/hotel/enuygun-hotel-registry.git')
  await page.getByTestId('registry-add').click()
  const card = page.locator('[data-testid^="registry-tr_demo_"]').first()
  await expect(card).toHaveAttribute('data-status', 'ok')
  await expect(card).toContainText('Ekip: enuygun-hotel')
  await expect(page.locator('[data-testid^="source-team:tr_"]')).toContainText('2 paket')

  // Paket Keşfet'te ekip rozetiyle görünür; kendiliğinden onay kapalıyken kurulum onay bekler.
  await nav(page).getByRole('button', { name: 'Keşfet', exact: true }).click()
  await page.getByTestId('marketplace-search').fill('aciklama')
  const packageCard = page.getByTestId('package-card-hotel/aciklama')
  await expect(packageCard.getByTestId('source-badge')).toContainText('Ekip: enuygun-hotel')
  await packageCard.click()
  await page.getByTestId('package-install').click()
  await expect(page).toHaveURL(/\/marketplace\/installs\/pi_demo_/)
  await expect(page.getByTestId('install-result')).toHaveCount(0)
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })

  // Kendiliğinden onay açılınca uygun paket onay beklemeden kurulur.
  await nav(page).getByRole('button', { name: 'Kaynaklar', exact: true }).click()
  await page.locator('[data-testid^="registry-auto-"]').check()
  await expect(page.locator('[data-testid^="registry-auto-"]')).toBeChecked()
  await nav(page).getByRole('button', { name: 'Keşfet', exact: true }).click()
  await page.getByTestId('marketplace-search').fill('aciklama')
  await page.getByTestId('package-card-hotel/aciklama').click()
  await page.getByTestId('package-install').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })

  // Kayıt defteri kaldırılınca örnekler durur ve "kaynak kaldırıldı" der.
  await nav(page).getByRole('button', { name: 'Kaynaklar', exact: true }).click()
  await page.locator('[data-testid^="registry-remove-tr_demo_"]').click()
  await expect(page.getByTestId('registry-remove-dialog')).toContainText('kaynak kaldırıldı')
  await page.getByTestId('registry-remove-confirm').click()
  await expect(page.getByTestId('registries-empty')).toBeVisible()
  await nav(page).getByRole('button', { name: 'Kurulu', exact: true }).click()
  await expect(page.locator('[data-testid^="installed-row-"]')).toHaveCount(2)
  await expect(page.locator('[data-testid^="source-removed-"]')).toHaveCount(2)
})

test('an installed package shows Güncelleme var, the update sheet lists escalations first, a failed update keeps the old version and a stale digest asks to re-read the diff', async ({ page }) => {
  await page.goto('/marketplace')
  await page.getByTestId('package-card-acme/echo-api').click()
  await page.getByTestId('package-install').click()
  await page.getByTestId('param-input-API_TOKEN').fill('e2e-gizli-anahtar')
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await page.getByTestId('install-open-instance').click()

  // Örnek sayfası ve Kurulu listesi güncellemeyi gösterir.
  await expect(page.getByTestId('update-open')).toContainText('v1.0.0 → v1.1.0')
  await nav(page).getByRole('button', { name: 'Kurulu', exact: true }).click()
  await expect(page.locator('[data-testid^="update-badge-"]')).toHaveText('Güncelleme var')
  await page.locator('[data-testid^="installed-row-"]').click()
  await page.getByTestId('update-open').click()

  // Güncelleme sayfası: yetki artışı en üstte, metin farkı katlanır, gizli değer korunur.
  await expect(page).toHaveURL(/\/marketplace\/installed\/pk_demo_\d+\/update$/)
  await expect(page.getByTestId('update-sheet').locator('section[data-testid]').first()).toHaveAttribute('data-testid', 'update-escalations')
  await expect(page.locator('[data-testid="update-escalation"]').first()).toContainText('yeni ya da değişen imaj')
  await expect(page.getByTestId('update-param-API_TOKEN')).toContainText('değer korunuyor')
  await expect(page.getByTestId('update-diff-text')).toHaveCount(0)
  await page.getByTestId('update-diff-toggle').click()
  await expect(page.getByTestId('update-diff-text')).toContainText('+version: 1.1.0')
  await expect(page.getByTestId('update-apply')).toBeDisabled()
  // Compose farkı dosya listesinin altında katlanır; yetki artışı varken onay kutusu işaretlenmeden uygulanamaz.
  await page.getByTestId('update-file-diff-toggle').click()
  await expect(page.getByTestId('update-file-diff-text')).toContainText('+ image: nginx:1.27.2')
  await page.getByTestId('param-input-BOLGE').fill('eu')
  await expect(page.getByTestId('update-apply')).toBeDisabled()
  await page.getByTestId('update-ack').check()
  await expect(page.getByTestId('update-apply')).toBeEnabled()

  // Kaynak farka bakarken değişir: eski özetle uygulama reddedilir, fark yeniden okunur.
  await page.evaluate(() => (window as unknown as { __agentshellDemo: { moveUpdateSource: () => void } }).__agentshellDemo.moveUpdateSource())
  await page.getByTestId('param-input-BOLGE').fill('hata')
  await page.getByTestId('update-apply').click()
  await expect(page.getByTestId('update-error')).toContainText('farkı yeniden incele')
  await page.getByTestId('update-reload').click()
  await expect(page.getByTestId('update-error')).toHaveCount(0)
  await expect(page.getByTestId('update-ack')).not.toBeChecked()

  // Başarısız güncelleme: eski sürümde kalır ve hata gösterilir.
  await page.getByTestId('param-input-BOLGE').fill('hata')
  await page.getByTestId('update-ack').check()
  await page.getByTestId('update-apply').click()
  await expect(page.getByTestId('update-failure')).toContainText('hâlâ v1.0.0 sürümündesin', { timeout: 6000 })
  await page.getByTestId('update-open-instance').click()
  await expect(page.getByTestId('instance-update-error')).toContainText('imaj çekilemedi')
  await expect(page.getByTestId('update-open')).toBeVisible()

  // Yeniden dene ve başarıyla uygula: sürüm yükselir, geçmiş satırı yazılır, rozet kaybolur.
  await page.getByTestId('update-open').click()
  await page.getByTestId('param-input-BOLGE').fill('eu')
  await page.getByTestId('update-ack').check()
  await page.getByTestId('update-apply').click()
  await expect(page.getByTestId('update-success')).toContainText('Güncellendi: v1.1.0', { timeout: 6000 })
  await page.getByTestId('update-open-instance').click()
  await expect(page.getByTestId('history-line')).toContainText('1.0.0 → 1.1.0 güncellendi')
  await expect(page.getByTestId('update-open')).toHaveCount(0)
  await expect(page.getByTestId('instance-update-error')).toHaveCount(0)
  await nav(page).getByRole('button', { name: 'Kurulu', exact: true }).click()
  await expect(page.locator('[data-testid^="update-badge-"]')).toHaveCount(0)
})

test('unverified sources are off by default, an unverified search shows the hint then the badges, the install sheet warns, and a raw image becomes a local recipe', async ({ page }) => {
  await page.goto('/marketplace')
  // Varsayılan: kapalı. Az doğrulanmış sonuç + kapalı anahtar -> Kaynaklar'a bağlanan ipucu; unverified sonuç yok.
  await page.getByTestId('marketplace-search').fill('redis')
  await expect(page.getByTestId('package-card-agentshell/redis')).toBeVisible()
  await expect(page.getByTestId('marketplace-external-hint')).toContainText("Docker Hub'da ara ve MCP Registry'de ara")
  await expect(page.locator('[data-testid^="package-card-dockerhub"]')).toHaveCount(0)
  await page.getByTestId('marketplace-external-hint-link').click()
  await expect(page).toHaveURL(/\/marketplace\/sources$/)
  await expect(page.getByTestId('external-toggle-dockerhub')).not.toBeChecked()
  await expect(page.getByTestId('external-toggle-mcpregistry')).not.toBeChecked()
  await expect(page.getByTestId('external-label-dockerhub')).toHaveText("Docker Hub'da ara")
  await expect(page.getByTestId('external-label-mcpregistry')).toHaveText("MCP Registry'de ara")
  await page.getByTestId('external-toggle-dockerhub').check()
  await expect(page.getByTestId('external-dockerhub')).toHaveAttribute('data-enabled', 'true')

  // Açıkken doğrulanmış sonuçların ardından rozetli ham imaj gelir; MCP Registry kapalı olduğu için ipucu sürer.
  await nav(page).getByRole('button', { name: 'Keşfet', exact: true }).click()
  await page.getByTestId('marketplace-search').fill('redis')
  const card = page.getByTestId('package-card-dockerhub/library/redis')
  await expect(card.getByTestId('source-badge')).toHaveText(/Ham imaj \(doğrulanmamış\)/)
  await expect(page.getByTestId('marketplace-external-hint')).toContainText("MCP Registry'de ara")
  await card.click()

  // Paket sayfası: etiket seçilir, uyarı görünür; kurulum sayfası belirgin uyarı taşır ve onaya kadar hiçbir şey kurmaz.
  await expect(page).toHaveURL(/\/marketplace\/packages\/dockerhub\/dockerhub\/library\/redis$/)
  await expect(page.getByTestId('package-version')).toHaveValue('7.4.1-alpine')
  await expect(page.getByTestId('package-warnings')).toContainText('Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi.')
  await page.getByTestId('package-install').click()
  await expect(page).toHaveURL(/\/marketplace\/installs\/pi_demo_/)
  await expect(page.getByTestId('install-unverified-warning')).toContainText('Doğrulanmamış kaynak: bu paketi AgentShell ya da ekibin denetlemedi. Ne çalışacağını aşağıda kontrol et.')
  await expect(page.getByTestId('install-image')).toContainText('library/redis@sha256:')
  await expect(page.getByTestId('install-image-tag')).toContainText('etiket: 7.4.1-alpine')
  await page.getByTestId('param-input-PORTS').fill('6379:6379')
  await page.getByTestId('param-input-VOLUME_PATH').fill('/data')
  await expect(page.getByTestId('install-result')).toHaveCount(0)
  await page.getByTestId('install-approve').click()
  await expect(page.getByTestId('install-result')).toHaveAttribute('data-status', 'ready', { timeout: 6000 })
  await page.getByTestId('install-open-instance').click()

  // Örnek sayfası: parametreler kurulumdan sonra sabittir; "Tarife çevir" yerel bir tarif yazar, aynı ad ikinci kez hata verir.
  await expect(page.getByTestId('instance-status')).toHaveText('Hazır')
  await expect(page.getByTestId('output-value-PORT_6379')).toBeVisible()
  await expect(page.getByTestId('fixed-param-PORTS')).toContainText('6379:6379')
  await page.getByTestId('recipe-open').click()
  await page.getByTestId('recipe-name').fill('acme/redis-dev')
  await page.getByTestId('recipe-confirm').click()
  await expect(page.getByTestId('recipe-result')).toContainText('Tarif Yerel kaynağa yazıldı; kurmak için kullanıcı onayı gerekir.')
  await page.getByTestId('recipe-open').click()
  await page.getByTestId('recipe-name').fill('acme/redis-dev')
  await page.getByTestId('recipe-confirm').click()
  await expect(page.getByTestId('recipe-error')).toContainText('zaten var')

  // Tarif Yerel kaynakta görünür (doğrulanmış), kurmak yine onay ister.
  await nav(page).getByRole('button', { name: 'Keşfet', exact: true }).click()
  await page.getByTestId('marketplace-search').fill('redis-dev')
  await expect(page.getByTestId('package-card-acme/redis-dev').getByTestId('source-badge')).toContainText('Yerel')
})
