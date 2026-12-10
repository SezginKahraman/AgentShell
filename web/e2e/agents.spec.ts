import { expect, test } from '@playwright/test'

test('the sidebar counts active conversations and the filter narrows the list', async ({ page }) => {
  await page.goto('/')
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  const agentsButton = nav.getByRole('button', { name: 'Agents', exact: true })
  await expect(agentsButton).toBeVisible()
  await expect(agentsButton.getByTestId('agents-count')).toHaveText('3')
  await agentsButton.click()
  await expect(page.getByTestId('agents-page')).toBeVisible()
  // Aktif: kullanıcıyı bekleyen agent hero'da, diğerleri kartlarda (hepsi agent-row).
  await expect(page.locator('[data-testid^="agent-row-"]')).toHaveCount(3)
  await expect(page.getByTestId('agents-hero')).toBeVisible()
  await expect(page.getByTestId('agents-card')).toHaveCount(2)
  await expect(page.getByTestId('agents-subline')).toContainText("agent açık · 1'i seni bekliyor")
  await page.getByTestId('agents-filter-approval').click()
  await expect(page.locator('[data-testid^="agent-row-"]')).toHaveCount(1)
  await expect(page.getByTestId('agents-hero-state')).toContainText(/onay bekliyor/i)
  await page.getByTestId('agents-filter-ended').click()
  await expect(page.getByTestId('agents-hero')).toHaveCount(0)
  await expect(page.locator('[data-testid^="agent-row-"]')).toHaveCount(1)
  await expect(page.locator('[data-testid^="agent-row-"]').first()).toContainText(/bitti/i)
})

test('opening a conversation shows its milestones, collapsed activity and screenshots', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Agents', exact: true }).click()
  await page.locator('[data-testid^="agent-row-3f9c21ab"]').click()
  await expect(page.getByTestId('chat-page')).toBeVisible()
  await page.getByTestId('chat-open-drawer').click()
  const drawer = page.getByTestId('agent-detail-drawer')
  await expect(drawer).toBeVisible()
  await expect(drawer).toContainText('HOT-38017 yatak tipi ve adedi')
  await expect(drawer).toContainText("Stage'e deploy etti")
  await expect(drawer).toContainText('MR açtı: hotel !7840')
  await expect(drawer.getByRole('link', { name: 'ekran görüntüsü' })).toBeVisible()
  const run = drawer.getByTestId('agent-activity-run')
  await expect(run).toContainText('okuma ve düzenleme')
  await expect(drawer).not.toContainText('Read · internal/booking/room.go')
  await run.getByRole('button', { name: 'göster' }).click()
  await expect(drawer).toContainText('Read · internal/booking/room.go')
  await page.keyboard.press('Escape')
  await expect(drawer).toBeHidden()
})

test('Takibi bırak removes the conversation from the list and the nav count', async ({ page }) => {
  await page.goto('/')
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  await nav.getByRole('button', { name: 'Agents', exact: true }).click()
  await expect(page.locator('[data-testid^="agent-row-"]')).toHaveCount(3)
  await page.locator('[data-testid^="agent-row-3f9c21ab"]').click()
  await page.getByTestId('chat-open-drawer').click()
  await page.getByTestId('agent-untrack').click()
  await expect(page.getByTestId('agent-detail-drawer')).toBeHidden()
  await nav.getByRole('button', { name: 'Agents', exact: true }).click()
  await expect(page.locator('[data-testid^="agent-row-"]')).toHaveCount(2)
  await expect(nav.getByRole('button', { name: 'Agents', exact: true }).getByTestId('agents-count')).toHaveText('2')
})

test('Settings installs the Claude Code plugin only after the listed commands are confirmed', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  const panel = page.getByTestId('claude-code-settings')
  await expect(panel.getByTestId('claude-code-status')).toContainText('Kurulu değil')
  await expect(panel).toContainText('2.1.227')
  await expect(panel).toContainText('http://127.0.0.1:4242/api/agent-events/claude-code')

  await page.getByTestId('claude-code-install').click()
  const actions = page.getByTestId('claude-code-actions')
  await expect(actions).toBeVisible()
  await expect(actions).toContainText('claude plugin marketplace add')
  await expect(actions).toContainText('claude plugin install agentshell@agentshell-local --scope user')
  await page.getByTestId('claude-code-actions-cancel').click()
  await expect(actions).toBeHidden()
  // Vazgeç hiçbir şey çalıştırmaz: durum hâlâ "Kurulu değil".
  await expect(panel.getByTestId('claude-code-status')).toContainText('Kurulu değil')

  await page.getByTestId('claude-code-install').click()
  await page.getByTestId('claude-code-actions-confirm').click()
  await expect(panel.getByTestId('claude-code-status')).toContainText('Kurulu ve etkin')
  await expect(panel.getByTestId('claude-code-result')).toContainText('Tamamlandı')

  // Onarım anahtarı kalıcı olarak açılır.
  const repair = panel.getByTestId('claude-code-repair')
  await expect(repair).not.toBeChecked()
  await repair.check()
  await expect(repair).toBeChecked()
  await expect(panel.getByTestId('claude-code-repair-recent')).toContainText('Eklenti yeniden etkinleştirildi')
})

test('Settings shows the old hooks diff and removes them only after the confirmation', async ({ page }) => {
  await page.goto('/')
  await page.getByRole('button', { name: 'Settings', exact: true }).click()
  const panel = page.getByTestId('claude-code-settings')
  await expect(panel.getByTestId('claude-code-old-hooks')).toBeVisible()
  await page.getByTestId('claude-code-remove-old').click()
  const diff = page.getByTestId('claude-code-diff')
  await expect(diff).toBeVisible()
  await expect(diff).toContainText('"hooks"')
  await expect(diff).toContainText('agent-events/claude-code')
  await page.getByTestId('claude-code-diff-cancel').click()
  await expect(diff).toBeHidden()
  await expect(panel.getByTestId('claude-code-old-hooks')).toBeVisible()

  await page.getByTestId('claude-code-remove-old').click()
  await page.getByTestId('claude-code-diff-confirm').click()
  await expect(panel.getByTestId('claude-code-backup')).toContainText('Yedek alındı')
  await expect(panel.getByTestId('claude-code-old-hooks')).toBeHidden()
})

test('the Agents page shows the hero for the agent that needs you, character cards, and a card opens its chat', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/agents')
  await expect(page.getByRole('heading', { name: 'Agents', level: 1 })).toHaveCount(1)
  const hero = page.getByTestId('agents-hero')
  await expect(hero).toBeVisible()
  await expect(hero.getByTestId('agent-bot')).toHaveAttribute('data-state', 'approval')
  await expect(hero.getByTestId('agents-hero-badge')).toHaveText('!')
  await expect(hero.getByTestId('agents-hero-title')).toContainText('OTS booking_room migration')
  await expect(hero.getByTestId('agents-hero-bubble')).not.toBeEmpty()
  await expect(hero.getByRole('link', { name: /Yanıtla/ })).toBeVisible()
  await expect(page.getByTestId('agents-grid-title')).toContainText("Diğer agent'lar · 2")
  const cards = page.getByTestId('agents-card')
  await expect(cards).toHaveCount(2)
  await expect(cards.first().getByTestId('agent-bot')).toBeVisible()
  // 3 sütun (≥1100 px): iki kart aynı satırda yan yana.
  const first = (await cards.nth(0).boundingBox())!
  const second = (await cards.nth(1).boundingBox())!
  expect(Math.abs(first.y - second.y)).toBeLessThan(2)
  expect(second.x).toBeGreaterThan(first.x + first.width - 1)
  // Kart sohbet sayfasını açar (sayfa yenilenmez).
  await page.evaluate(() => { (window as unknown as { __m: string }).__m = 'same' })
  await cards.first().getByRole('link').click()
  await expect(page).toHaveURL(/\/agents\/[0-9a-f]{8}-/)
  await expect(page.getByTestId('chat-page')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as { __m: string }).__m)).toBe('same')
  // Yanıtla da hero agent'ın sohbetini açar.
  await page.getByTestId('chat-back').click()
  await page.getByTestId('agents-hero-reply').click()
  await expect(page.getByTestId('chat-page')).toHaveAttribute('data-session', /^b71e04d2/)
})

test('the card menu keeps the old actions: details drawer and untrack', async ({ page }) => {
  await page.goto('/agents')
  const card = page.getByTestId('agents-card').first()
  const id = (await card.getByRole('link').getAttribute('data-testid'))!.replace('agent-row-', '')
  await page.getByTestId(`agent-menu-${id}`).click()
  await page.getByTestId('agent-menu-details').click()
  await expect(page.getByTestId('agent-detail-drawer')).toBeVisible()
  await page.keyboard.press('Escape')
  await page.getByTestId(`agent-menu-${id}`).click()
  await page.getByTestId('agent-menu-untrack').click()
  await expect(page.locator(`[data-testid="agent-row-${id}"]`)).toHaveCount(0)
})

test('a narrow viewport shows one column and stacks the hero', async ({ page }) => {
  await page.setViewportSize({ width: 600, height: 900 })
  await page.goto('/agents')
  const cards = page.getByTestId('agents-card')
  const first = (await cards.nth(0).boundingBox())!
  const second = (await cards.nth(1).boundingBox())!
  expect(second.y).toBeGreaterThan(first.y + first.height - 1)
  const hero = page.getByTestId('agents-hero')
  const bot = (await hero.getByTestId('agent-bot').boundingBox())!
  const title = (await hero.getByTestId('agents-hero-title').boundingBox())!
  expect(title.y).toBeGreaterThan(bot.y + bot.height - 1)
})
