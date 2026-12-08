import { expect, test, type Page } from '@playwright/test'

async function openHTTP(page: Page) {
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'HTTP', exact: true }).click()
  await expect(page.getByTestId('http-page')).toBeVisible()
  await expect(page.getByTestId('http-request-name')).toHaveValue('Health')
}

test('compare shows a changed field, ignores a noisy one and switches to the raw line diff', async ({ page }) => {
  await page.setViewportSize({ width: 1600, height: 900 })
  await openHTTP(page)
  // Koleksiyon başlığı geniş ekranda tek satırda (yaklaşık 53px) kalır; Compare düğmesi istek satırında olduğundan etkilemez.
  const header = page.getByTestId('http-collection-name').locator('xpath=..')
  const headerBox = await header.boundingBox()
  expect(headerBox?.height ?? 0).toBeGreaterThan(44)
  expect(headerBox?.height ?? 999).toBeLessThan(62)

  await page.getByTestId('compare-http-request').click()
  await expect(page.getByTestId('http-compare')).toBeVisible()
  await expect(page.getByTestId('compare-left-env')).toHaveValue('local')
  await expect(page.getByTestId('compare-right-env')).toHaveValue('prod')
  await page.getByTestId('compare-run').click()

  await expect(page.getByTestId('compare-side-left-env')).toHaveText('local')
  await expect(page.getByTestId('compare-side-left-status')).toHaveText('200')
  await expect(page.getByTestId('compare-side-left-host')).toHaveText('127.0.0.1:8080')
  await expect(page.getByTestId('compare-side-right-env')).toHaveText('prod')
  await expect(page.getByTestId('compare-side-right-host')).toHaveText('api.example.com')
  await expect(page.getByTestId('compare-side-right-duration')).toHaveText('48 ms')

  // Fields varsayılan sekmedir.
  await expect(page.getByTestId('compare-tab-fields')).toHaveAttribute('aria-selected', 'true')
  const rate = page.locator('[data-testid="compare-field-row"][data-path="hotels[0].final_rate"]')
  await expect(rate).toBeVisible()
  await expect(rate).toHaveAttribute('data-kind', 'changed')
  await expect(rate.getByTestId('compare-field-left')).toHaveText('1250.5')
  await expect(rate.getByTestId('compare-field-right')).toHaveText('1310')

  // Tür süzgeci ve yoksayma.
  await page.getByTestId('compare-kind-added').click()
  await expect(page.getByTestId('compare-field-row')).toHaveCount(1)
  await expect(page.locator('[data-testid="compare-field-row"][data-path="cache"]')).toBeVisible()
  await page.getByTestId('compare-kind-all').click()
  const requestID = page.locator('[data-testid="compare-field-row"][data-path="request_id"]')
  await expect(requestID).toBeVisible()
  await requestID.getByTestId('compare-ignore-path').click()
  await expect(requestID).toHaveCount(0)
  await expect(page.getByTestId('compare-ignored')).toContainText('request_id')
  await page.getByTestId('compare-unignore').click()
  await expect(requestID).toBeVisible()
  await requestID.getByTestId('compare-ignore-path').click()
  await expect(requestID).toHaveCount(0)

  // Raw sekmesi: anahtarları sıralı JSON, yan yana satır farkıyla.
  await page.getByTestId('compare-tab-raw').click()
  await expect(page.getByTestId('compare-raw')).toBeVisible()
  await expect(page.getByTestId('compare-raw')).toContainText('"final_rate": 1250.5')
  await expect(page.getByTestId('compare-raw')).toContainText('"final_rate": 1310')
  await expect(page.locator('[data-testid="compare-raw-row"][data-kind="changed"]').first()).toBeVisible()

  // Escape pencereyi kapatır; yoksayılan yol oturum boyunca hatırlanır.
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('http-compare')).toHaveCount(0)
  await page.getByTestId('compare-http-request').click()
  await page.getByTestId('compare-run').click()
  await expect(page.getByTestId('compare-ignored')).toContainText('request_id')
})

test('compare asks before sending an unsafe method and names both hosts', async ({ page }) => {
  await openHTTP(page)
  await page.getByTestId('import-curl').click()
  await page.getByTestId('curl-input').fill("curl -X POST 'http://127.0.0.1:8080/v1/hotels' -H 'Content-Type: application/json' --data-raw '{\"city\":\"IST\"}'")
  await page.getByTestId('import-curl-submit').click()
  await expect(page.getByTestId('http-request-url')).toHaveValue('{{API_URL}}/v1/hotels')

  await page.getByTestId('compare-http-request').click()
  await page.getByTestId('compare-run').click()
  await expect(page.getByTestId('compare-confirm')).toBeVisible()
  await expect(page.getByTestId('compare-confirm-left')).toHaveText('127.0.0.1:8080')
  await expect(page.getByTestId('compare-confirm-right')).toHaveText('api.example.com')
  await expect(page.getByTestId('compare-side-left')).toHaveCount(0)

  await page.getByTestId('compare-confirm-cancel').click()
  await expect(page.getByTestId('compare-confirm')).toHaveCount(0)
  await expect(page.getByTestId('compare-side-left')).toHaveCount(0)

  await page.getByTestId('compare-run').click()
  await page.getByTestId('compare-confirm-send').click()
  await expect(page.getByTestId('compare-side-right-status')).toHaveText('200')
  await expect(page.getByTestId('compare-fields')).toBeVisible()
})

test('compare refuses two identical environments', async ({ page }) => {
  await openHTTP(page)
  await page.getByTestId('compare-http-request').click()
  await page.getByTestId('compare-right-env').selectOption('local')
  await page.getByTestId('compare-run').click()
  await expect(page.getByTestId('compare-error')).toContainText('two different environments')
})
