import { expect, test } from '@playwright/test'

for (const width of [1440, 390]) {
  test(`a model is changed and a step added on the flows page at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await page.goto('/flows')
    const slack = page.getByTestId('flow-slack')
    await slack.getByRole('combobox', { name: 'Taslağı yazar: model' }).selectOption('claude-sonnet-5-6')
    await expect(slack.getByText('Kaydedildi')).toBeVisible()
    await slack.getByRole('button', { name: /^Adım ekle/ }).click()
    await slack.getByRole('button', { name: 'Ekle', exact: true }).click()
    await expect(slack.getByTestId('flow-step')).toHaveCount(4)
    await expect(slack.getByRole('combobox', { name: 'Taslağı yazar: model' })).toHaveValue('claude-sonnet-5-6')

    const own = page.getByTestId('flow-sabah-ozeti')
    await own.getByRole('button', { name: 'Dene' }).click()
    await expect(own.getByTestId('flow-trial')).toContainText('Canlıda gönderilirdi')
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)

    await page.getByRole('button', { name: 'Ajana anlat' }).click()
    await expect(page.getByTestId('new-chat-model')).toHaveValue('opus')
    const prompt = page.getByTestId('new-chat-prompt')
    await expect(prompt).toBeFocused()
    await page.keyboard.type('her sabah')
    await expect(prompt).toHaveValue(/save_flow.*İstediğim: her sabah$/)
  })
}

test('a proposal of an agent is read and applied', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/flows')
  const slack = page.getByTestId('flow-slack')
  await expect(slack.getByTestId('flow-proposal')).toContainText('doğrulayamadığını taslaktan çıkar.')
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
  await slack.getByRole('button', { name: 'Uygula' }).click()
  await expect(slack.getByTestId('flow-proposal')).toHaveCount(0)
  await expect(slack.getByTestId('flow-step')).toHaveCount(4)
})

test('a watcher in the lounge opens its flow', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByTestId('watcher-parny').click()
  await page.getByRole('link', { name: 'Adımlar ve modeller' }).click()
  await expect(page).toHaveURL(/\/flows\?flow=parny$/)
  await expect(page.getByTestId('flow-parny')).toBeInViewport()
})
