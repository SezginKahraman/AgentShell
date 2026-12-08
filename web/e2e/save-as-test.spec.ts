import { expect, test } from '@playwright/test'

test('a saved HTTP request becomes a test with a field assertion and runs from the Tests page', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'HTTP', exact: true }).click()
  await expect(page.getByTestId('http-page')).toBeVisible()
  await page.getByTestId('http-request-http-health').click()
  await page.getByTestId('send-http-request').click()
  await expect(page.getByTestId('http-response')).toContainText('"status"')

  await page.getByTestId('save-as-test').click()
  const dialog = page.getByTestId('save-as-test-dialog')
  await expect(dialog).toBeVisible()
  await expect(page.getByTestId('save-as-test-name')).toHaveValue('Health')
  await expect(page.getByTestId('save-as-test-stack')).toHaveValue('stack-internal')
  await expect(page.getByTestId('save-as-test-status')).toHaveValue('200')
  await expect(page.getByTestId('save-as-test-dirty')).toHaveCount(0)

  // Son yanıttaki üst düzey anahtar tek tıkla not_empty satırı olur.
  await page.getByTestId('save-as-test-assertions-suggest-status').click()
  await expect(page.getByTestId('save-as-test-assertions-path')).toHaveValue('status')
  await expect(page.getByTestId('save-as-test-assertions-op')).toHaveValue('not_empty')
  await page.getByTestId('save-as-test-name').fill('Health returns a status')
  await page.getByTestId('save-as-test-submit').click()
  await expect(page.getByTestId('save-as-test-done')).toContainText('Health returns a status')

  await page.getByTestId('save-as-test-open-tests').click()
  await expect(page).toHaveURL(/\/tests$/)
  const card = page.getByTestId(/^test-card-/).filter({ hasText: 'Health returns a status' })
  await expect(card).toBeVisible()
  await expect(card).toContainText('GET Health · {{API_URL}}/health')
  await expect(card).toContainText('1 assertion')

  await card.locator('[data-testid^="run-test-"]').click()
  await expect(page.getByTestId('test-detail-drawer')).toBeVisible()
  await expect(page.getByTestId('check-log-panel')).toContainText('✓ status not_empty')
})

test('Save as test warns about unsaved edits and works without a last response', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'HTTP', exact: true }).click()
  await expect(page.getByTestId('http-page')).toBeVisible()
  await page.getByTestId('http-request-http-health').click()
  await page.getByTestId('save-as-test').click()
  await expect(page.getByTestId('save-as-test-dialog')).toBeVisible()
  // Yanıt yokken öneri çipi çıkmaz; beklenti satırı elle eklenir.
  await expect(page.locator('[data-testid^="save-as-test-assertions-suggest-"]')).toHaveCount(0)
  await page.getByTestId('save-as-test-assertions-add').click()
  await expect(page.getByTestId('save-as-test-assertions-row')).toHaveCount(1)
  await page.getByTestId('save-as-test-assertions-remove').click()
  await expect(page.getByTestId('save-as-test-assertions-row')).toHaveCount(0)
  await page.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(page.getByTestId('save-as-test-dialog')).toHaveCount(0)

  await page.getByTestId('http-request-url').fill('http://127.0.0.1:8080/health?edited=1')
  await expect(page.getByTestId('http-save-state')).toHaveText('Unsaved')
  await page.getByTestId('save-as-test').click()
  await expect(page.getByTestId('save-as-test-dirty')).toContainText('last saved version')
})
