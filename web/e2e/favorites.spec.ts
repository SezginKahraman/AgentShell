import { expect, test } from '@playwright/test'

test('a starred record opens from the sidebar and the shortcut list until its star is removed', async ({ page }) => {
  await page.goto('/')
  const favorites = page.getByTestId('favorites')
  await expect(favorites.getByTitle(/^HOT-38017 · /)).toBeVisible()

  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'HTTP', exact: true }).click()
  const name = await page.getByTestId('http-request-name').inputValue()
  await page.locator('[data-testid^="star-http-"]').click()
  await expect(favorites).toContainText(name)

  await favorites.getByTitle(/^HOT-38017 · /).click()
  await expect(page).toHaveURL(/\/work-items\/HOT-38017$/)
  await expect(page.getByTestId('star-item-HOT-38017')).toHaveAttribute('aria-pressed', 'true')

  await page.keyboard.press('ControlOrMeta+k')
  await page.getByLabel('Madde, sohbet, servis, istek ya da sayfa ara').fill(name)
  await page.getByRole('option', { name: new RegExp(`${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}.*HTTP isteği`) }).click()
  await expect(page).toHaveURL(/\/http$/)
  await expect(page.getByTestId('http-request-name')).toHaveValue(name)

  await page.locator('[data-testid^="star-http-"]').click()
  await expect(favorites).not.toContainText(name)
})

test('a starred message is marked when opened from the sidebar', async ({ page }) => {
  await page.goto('/lounge')
  const line = page.getByTestId('lounge-message').first()
  const id = await line.getAttribute('data-message')
  await line.hover()
  await page.getByTestId(`star-message-${id}`).click()
  await page.getByTestId('favorites').locator('button').first().click()
  await expect(page.locator(`[data-message="${id}"]`)).toHaveClass(/bg-amber-soft/)
})

test('a chat is starred from its row in the lounge', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByRole('tab', { name: /Ajanlar/ }).click()
  const row = page.getByTestId('lounge-member').first()
  await row.hover()
  await row.locator('[data-testid^="star-chat-"]').click()
  await page.getByTestId('favorites').locator('button').first().click()
  await expect(page).toHaveURL(/\/agents\/.+/)
  await expect(page.locator('[data-testid^="star-chat-"]').first()).toHaveAttribute('aria-pressed', 'true')
})
