import { expect, test, type Page } from '@playwright/test'

async function openHealthRequest(page: Page) {
  await page.getByRole('navigation', { name: 'Ana menü' }).getByRole('button', { name: 'HTTP', exact: true }).click()
  await expect(page.getByTestId('http-page')).toBeVisible()
  await page.getByTestId('http-request-http-health').click()
}

async function send(page: Page, sequence: number) {
  await page.getByTestId('send-http-request').click()
  await expect(page.getByTestId('http-response')).toContainText(`"sequence": ${sequence}`)
}

test('every send is listed in the response history and a past response can be viewed', async ({ page }) => {
  await page.goto('/')
  await openHealthRequest(page)
  await page.getByTestId('http-history').click()
  await expect(page.getByTestId('http-history-empty')).toBeVisible()
  await page.keyboard.press('Escape')

  await send(page, 1)
  await send(page, 2)
  await page.getByTestId('http-history').click()
  const entries = page.locator('[data-testid^="history-entry-"]')
  await expect(entries).toHaveCount(2)
  await expect(entries.first()).toContainText('200')
  await expect(entries.first()).toContainText('local')

  // Listedeki ikinci satır en eski yanıttır (sıra yeniden eskiye).
  await entries.nth(1).click()
  await expect(page.getByTestId('history-viewing')).toContainText('Eski yanıt')
  await expect(page.getByTestId('http-response')).toContainText('"sequence": 1')
  await page.getByTestId('history-back-to-latest').click()
  await expect(page.getByTestId('history-viewing')).toHaveCount(0)
  await expect(page.getByTestId('http-response')).toContainText('"sequence": 2')
})

test('two history entries open in the compare view without environment pickers or a run button', async ({ page }) => {
  await page.goto('/')
  await openHealthRequest(page)
  await send(page, 1)
  await send(page, 2)
  await page.getByTestId('http-history').click()
  await expect(page.getByTestId('history-compare')).toBeDisabled()
  const picks = page.locator('[data-testid^="history-pick-"]')
  await picks.nth(0).check()
  await expect(page.getByTestId('history-compare')).toBeDisabled()
  await picks.nth(1).check()
  await page.getByTestId('history-compare').click()

  const compare = page.getByTestId('http-compare')
  await expect(compare).toContainText('Yanıtları karşılaştır')
  await expect(page.getByTestId('compare-left-env')).toHaveCount(0)
  await expect(page.getByTestId('compare-right-env')).toHaveCount(0)
  await expect(page.getByTestId('compare-run')).toHaveCount(0)
  await expect(page.getByTestId('compare-side-left-time')).toBeVisible()
  await expect(page.getByTestId('compare-side-right-time')).toBeVisible()
  const row = page.getByTestId('compare-field-row').filter({ hasText: 'sequence' })
  await expect(row.getByTestId('compare-field-left')).toHaveText('1')
  await expect(row.getByTestId('compare-field-right')).toHaveText('2')
  await page.getByTestId('compare-close').click()
  await expect(compare).toHaveCount(0)
})

test('the history limit is a Settings field with validation and caps the stored responses', async ({ page }) => {
  await page.goto('/settings')
  const limit = page.getByTestId('http-history-limit')
  await expect(limit).toHaveValue('5')
  await limit.fill('51')
  await page.getByTestId('http-history-limit-save').click()
  await expect(page.getByTestId('http-history-limit-message')).toContainText('1 ile 50 arasında')
  await limit.fill('2')
  await page.getByTestId('http-history-limit-save').click()
  await expect(page.getByTestId('http-history-limit-message')).toContainText('Kaydedildi')

  await openHealthRequest(page)
  await send(page, 1)
  await send(page, 2)
  await send(page, 3)
  await page.getByTestId('http-history').click()
  await expect(page.locator('[data-testid^="history-entry-"]')).toHaveCount(2)
})
