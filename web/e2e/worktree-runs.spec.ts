import { expect, test, type Page } from '@playwright/test'

const card = (page: Page, id: string) => page.getByTestId(`command-card-${id}`)
const dialog = (page: Page) => page.getByTestId('worktree-dialog')

test('a launcher card shows its worktree copy and only launchers with the block can start one', async ({ page }) => {
  await page.goto('/services')
  const row = card(page, 'cmd-api').getByTestId('worktree-run-run-api-worktree')
  await expect(row).toContainText('feature/payment-retry')
  await expect(row).toContainText(':8180')
  await expect(row.getByRole('button', { name: 'Durdur: feature/payment-retry' })).toBeVisible()
  await expect(row.getByRole('button', { name: 'Yeniden başlat: feature/payment-retry' })).toBeVisible()
  await expect(card(page, 'cmd-web').getByRole('button', { name: 'Worktree\'den başlat' })).toBeVisible()
  await expect(card(page, 'cmd-worker').getByRole('button', { name: 'Worktree\'den başlat' })).toHaveCount(0)
})

test('starting from a worktree shows the new address and a stopped upstream reads as down', async ({ page }) => {
  await page.goto('/services')
  await card(page, 'cmd-web').getByRole('button', { name: 'Worktree\'den başlat' }).click()
  await expect(dialog(page)).toContainText('Veritabanı, Redis indeksi ve kuyruklar ana servisle ortaktır.')
  await expect(page.getByTestId('command-detail-drawer')).toHaveCount(0)
  await dialog(page).getByRole('radio', { name: /fix\/cart-total/ }).check()
  await dialog(page).getByRole('combobox', { name: 'Backend API' }).selectOption({ label: 'feature/payment-retry (:8180)' })
  await dialog(page).getByRole('button', { name: 'Başlat', exact: true }).click()
  await expect(dialog(page).getByRole('status')).toContainText('localhost:3100')
  await dialog(page).getByRole('button', { name: 'Kapat', exact: true }).click()

  const web = card(page, 'cmd-web')
  await expect(web).toContainText('fix/cart-total')
  await expect(web).toContainText('Backend API: feature/payment-retry (:8180)')
  await expect(web.getByTestId('stop-command-cmd-web')).toBeVisible()

  // Aynı worktree ikinci kez seçilemez.
  await web.getByRole('button', { name: 'Worktree\'den başlat' }).click()
  await expect(dialog(page).getByRole('radio', { name: /fix\/cart-total/ })).toBeDisabled()
  await page.keyboard.press('Escape')
  await expect(dialog(page)).toHaveCount(0)

  await card(page, 'cmd-api').getByRole('button', { name: 'Durdur: feature/payment-retry' }).click()
  await expect(web).toContainText('Backend API: kapalı')
  await expect(card(page, 'cmd-api').getByTestId('worktree-run-run-api-worktree')).toHaveCount(0)
  await expect(card(page, 'cmd-api').getByTestId('stop-command-cmd-api')).toBeVisible()
})

test('the dialog works from the keyboard', async ({ page }) => {
  await page.goto('/services')
  await card(page, 'cmd-web').getByRole('button', { name: 'Worktree\'den başlat' }).focus()
  await page.keyboard.press('Enter')
  await expect(dialog(page).getByRole('radio', { name: /^main/ })).toBeFocused()
  await page.keyboard.press('Space')
  await page.keyboard.press('ArrowDown')
  await expect(dialog(page).getByRole('radio', { name: /feature\/payment-retry/ })).toBeChecked()
  await page.keyboard.press('Enter')
  await expect(dialog(page).getByRole('status')).toContainText('feature/payment-retry başladı')
})

test('a newer worktree run never stands in for the launcher main run', async ({ page }) => {
  await page.goto('/services')
  await card(page, 'cmd-api').getByTestId('stop-command-cmd-api').click()
  await expect(card(page, 'cmd-api').getByTestId('start-command-cmd-api')).toBeVisible()
  await card(page, 'cmd-api').getByRole('button', { name: 'Worktree\'den başlat' }).click()
  await dialog(page).getByRole('radio', { name: /fix\/cart-total/ }).check()
  await dialog(page).getByRole('button', { name: 'Başlat', exact: true }).click()
  await dialog(page).getByRole('button', { name: 'Kapat', exact: true }).click()

  await card(page, 'cmd-api').getByRole('heading', { name: 'Backend API' }).click()
  const drawer = page.getByTestId('command-detail-drawer')
  await drawer.getByTestId('command-tab-logs').click()
  await expect(drawer.getByTestId('command-log-panel')).toBeVisible()
  await expect(drawer.locator('select')).toHaveValue('hist-api')
  await drawer.getByTestId('command-tab-runs').click()
  await expect(drawer.getByTitle(/worktree: .*cart-total/)).toContainText('fix/cart-total')
})
