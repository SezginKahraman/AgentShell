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
