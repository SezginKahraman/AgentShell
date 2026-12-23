import { expect, test } from '@playwright/test'

test('Meydan shows the stream and members, sends a message and clears the unread count', async ({ page }) => {
  const problems: string[] = []
  page.on('console', entry => { if (entry.type() === 'error') problems.push(entry.text()) })
  await page.goto('/')
  await expect(page.getByTestId('lounge-count')).toHaveText('8')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Meydan', exact: true }).click()
  await expect(page).toHaveURL(/\/lounge$/)
  await expect(page.getByTestId('lounge-count')).toHaveText('1') // onay bekleyen Slack cevabı
  await expect(page.getByTestId('lounge-member')).toHaveCount(3)
  await page.getByTestId('lounge-member').first().getByTitle('@Yatak tipi seçimi yaz').click()
  await page.getByLabel('Meydana yaz').pressSequentially('eline sağlık')
  await page.keyboard.press('Enter')
  const last = page.getByTestId('lounge-message').last()
  await expect(last).toContainText('@Yatak tipi seçimi eline sağlık')
  await expect(last).toBeInViewport()
  const row = page.getByTestId('lounge-member').nth(1)
  await row.hover()
  await row.getByTitle('Adını değiştir').click()
  await page.getByLabel('Ajanın adı').fill('Kabuk işleri')
  await page.keyboard.press('Enter')
  await expect(row).toContainText('Kabuk işleri')
  await expect(page.getByTestId('lounge-stream')).toContainText('Kabuk işleri')
  await page.reload()
  await expect(page.getByTestId('lounge-count')).toHaveText('1') // onay bekleyen Slack cevabı
  expect(problems).toEqual([])
})

for (const [width, height] of [[1440, 900], [1024, 768], [390, 844]] as const) {
  test(`Meydan fits ${width}x${height} without sideways scrolling`, async ({ page }) => {
    await page.setViewportSize({ width, height })
    await page.goto('/lounge')
    await expect(page.getByTestId('lounge-message').first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    await page.getByLabel('Meydana yaz').scrollIntoViewIfNeeded()
    await expect(page.getByLabel('Meydana yaz')).toBeInViewport()
  })
}

test('Runs, History and Logs are tabs of one page with their own addresses', async ({ page }) => {
  await page.goto('/runs')
  const link = page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Runs', exact: true })
  for (const id of ['history', 'logs', 'runs']) {
    await page.getByTestId(`runs-tab-${id}`).click()
    await expect(page).toHaveURL(new RegExp(`/${id}$`))
    await expect(page.getByTestId(`runs-tab-${id}`)).toHaveAttribute('aria-selected', 'true')
    await expect(link).toHaveAttribute('aria-current', 'page')
  }
})

test('a Slack answer is edited and approved in Meydan, and the waiting strip follows', async ({ page }) => {
  await page.goto('/lounge')
  await expect(page.getByTestId('lounge-waiting')).toContainText('cevabı onayını bekliyor')
  const card = page.getByTestId('reply-card-1')
  // Kart kapalıyken yer kaplamaz: sohbet ilk ekranda kalır.
  await expect(card).toBeHidden()
  await expect(page.getByLabel('Meydana yaz')).toBeInViewport()
  await page.getByTestId('lounge-waiting').getByRole('button', { name: /cevabı onayını bekliyor/ }).first().click()
  await card.getByRole('textbox').fill('Yarın öğlen canlıda.')
  await card.getByRole('button', { name: 'Onayla ve gönder' }).click()
  await expect(card.getByTestId('reply-state')).toHaveText('Slack ajanı gönderiyor')
  await expect(card).toContainText('Yarın öğlen canlıda.')
  await page.keyboard.press('Escape')
  await expect(card).toBeHidden()
  await expect(page.getByTestId('lounge-waiting')).not.toContainText('cevabı onayını bekliyor')
  await expect(page.getByTestId('lounge-count')).toHaveCount(0)
})
