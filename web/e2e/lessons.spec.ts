import { expect, test } from '@playwright/test'

test('a failed run with a known error shows the recorded fix', async ({ page }) => {
  await page.goto('/history')
  await expect(page.getByTestId('known-error-chip')).toHaveCount(1)
  await page.getByTestId('history-command-hist-build').click()
  const drawer = page.getByTestId('run-detail-drawer')
  await expect(drawer.getByTestId('lesson-notes')).toContainText('Paketler kurulmamış')
  await expect(drawer.getByTestId('lesson-notes').getByRole('link')).toHaveAttribute('href', 'http://127.0.0.1:4873')
  await drawer.getByRole('tab', { name: 'Logs' }).click()
  await expect(drawer.getByTestId('lesson-notes')).toContainText('npm ci')
  await page.getByRole('button', { name: 'Close run details' }).last().click()
  await page.getByTestId('history-command-hist-test').click()
  await expect(drawer.getByTestId('run-output-preview')).toContainText('GET /health 200')
  await expect(drawer.getByTestId('lesson-notes')).toHaveCount(0)
})
