import { expect, test } from '@playwright/test'

test('Meydan shows the stream and members, sends a message and clears the unread count', async ({ page }) => {
  const problems: string[] = []
  page.on('console', entry => { if (entry.type() === 'error') problems.push(entry.text()) })
  await page.goto('/')
  await expect(page.getByTestId('lounge-count')).toHaveText('10')
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Meydan', exact: true }).click()
  await expect(page).toHaveURL(/\/lounge$/)
  await expect(page.getByTestId('lounge-count')).toHaveText('3') // Slack cevabı, soru kartı ve izin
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
  await expect(page.getByTestId('lounge-count')).toHaveText('3') // Slack cevabı, soru kartı ve izin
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
  await expect(page.getByTestId('lounge-waiting')).toContainText('1 Slack cevabı')
  const card = page.getByTestId('reply-card-1')
  // Kart kapalıyken yer kaplamaz: sohbet ilk ekranda kalır.
  await expect(card).toBeHidden()
  await expect(page.getByLabel('Meydana yaz')).toBeInViewport()
  await page.getByRole('button', { name: '1 Slack cevabı' }).click()
  await page.getByTestId('inbox-1').click()
  await card.getByRole('textbox').fill('Yarın öğlen canlıda.')
  await card.getByRole('button', { name: 'Onayla ve gönder' }).click()
  // Sırada kart kalmadığı için pencere kendiliğinden kapanır.
  await expect(card).toBeHidden()
  await page.getByTestId('inbox-1').click()
  await expect(card.getByTestId('reply-state')).toHaveText('Slack ajanı gönderiyor')
  await expect(card).toContainText('Yarın öğlen canlıda.')
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('lounge-waiting')).not.toContainText('Slack cevabı')
  await expect(page.getByTestId('lounge-count')).toHaveText('2') // kalan soru kartı ve izin
})

test('a page opens from its card with the diagram drawn, and from the item page', async ({ page }) => {
  const problems: string[] = []
  page.on('console', entry => { if (entry.type() === 'error') problems.push(entry.text()) })
  const outside: string[] = [] // panelin kendi yazı tipi dışında
  page.on('request', request => { if (/^https?:/.test(request.url()) && new URL(request.url()).hostname !== '127.0.0.1' && !/^fonts\./.test(new URL(request.url()).hostname)) outside.push(request.url()) })
  await page.goto('/lounge')
  const card = page.getByTestId('page-card')
  await card.scrollIntoViewIfNeeded()
  const drawn = (image: Element) => (image as HTMLImageElement).complete && (image as HTMLImageElement).naturalWidth > 100
  await expect.poll(() => card.locator('img').evaluate(drawn)).toBe(true)
  await card.click()
  const dialog = page.getByRole('dialog', { name: 'Yatak tipi seçimi nasıl akıyor' })
  await expect.poll(() => dialog.getByAltText('Şema').evaluate(drawn)).toBe(true)
  await expect(dialog.getByRole('table')).toContainText('Gateway')
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await page.goto('/work-items/HOT-38017')
  await page.getByTestId('item-pages').getByTestId('page-row').click()
  await expect(dialog.getByAltText('Şema')).toBeVisible()
  expect((await dialog.boundingBox())!.width).toBeGreaterThan(900) // pencere kenar sütununun içine sıkışmaz
  expect(problems).toEqual([])
  expect(outside).toEqual([])
})

test('the address of a notification opens its card once', async ({ page }) => {
  await page.goto('/lounge?reply=1')
  await expect(page.getByTestId('reply-card-1')).toBeVisible()
  await expect(page).toHaveURL(/\/lounge$/)
  await page.reload()
  await expect(page.getByTestId('lounge-message').first()).toBeVisible()
  await expect(page.getByTestId('reply-card-1')).toBeHidden()
  // Başka sayfadayken gelen bildirim: sayfa yeniden yüklenmeden açılır.
  await page.goto('/runs')
  await page.evaluate(() => (window as unknown as { agentshellOpen: (url: string) => void }).agentshellOpen('/lounge?message=9'))
  await expect(page.locator('[data-message="9"]')).toBeInViewport()
})

test('Cmd+K lists the shortcuts and goes to a page, Cmd+Shift+R loads the panel again', async ({ page }) => {
  await page.goto('/lounge')
  await expect(page.getByLabel('Meydana yaz')).toBeVisible()
  await page.keyboard.press('Control+k')
  await expect(page.getByTestId('shortcuts')).toContainText('Pencereyi yeniden yükle')
  await page.keyboard.type('ports')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(/\/ports$/)
  await expect(page.getByTestId('shortcuts')).toHaveCount(0)
  await page.evaluate(() => { (window as unknown as { marker?: number }).marker = 1 })
  await Promise.all([page.waitForEvent('load'), page.keyboard.press('Control+Shift+R')])
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker)).toBeUndefined()
  await expect(page).toHaveURL(/\/ports$/)
})

test('the message box grows with the text and keeps the height the user dragged', async ({ page }) => {
  await page.goto('/lounge')
  const box = page.getByLabel('Meydana yaz'), height = async () => (await box.boundingBox())!.height
  expect(await height()).toBe(48)
  await box.fill(Array(6).fill('satır').join('\n'))
  expect(await height()).toBeGreaterThan(150)
  expect(await box.evaluate(node => node.scrollHeight <= node.clientHeight)).toBe(true)
  await box.fill('')
  expect(await height()).toBe(48)
  const edge = page.getByRole('separator', { name: 'Yazı kutusunun boyu' }), at = (await edge.boundingBox())!
  await page.mouse.move(at.x + at.width / 2, at.y + 8)
  await page.mouse.down()
  await page.mouse.move(at.x + at.width / 2, at.y - 112, { steps: 4 })
  await page.mouse.up()
  expect(await height()).toBe(168)
  await page.reload()
  await expect.poll(height).toBe(168)
  await expect(page.getByRole('button', { name: 'Gönder', exact: true })).toBeInViewport()
  await edge.dblclick()
  expect(await height()).toBe(48)
})

test('clicking an agent opens its chat; going back keeps the unfinished message', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByLabel('Meydana yaz').fill('yarım kalan mesaj')
  await page.getByTestId('lounge-member').first().getByTestId('agent-bot').click()
  await expect(page).toHaveURL(/\/agents\/.+/)
  await page.getByRole('button', { name: 'Meydan', exact: true }).last().click()
  await expect(page).toHaveURL(/\/lounge$/)
  await expect(page.getByLabel('Meydana yaz')).toHaveValue('yarım kalan mesaj')
  await page.getByTestId('closed-chats').getByRole('button', { name: 'Nexo', exact: true }).click()
  await expect(page).toHaveURL(/\/agents\/closed-1$/)
})

test('an answer stays in its talk and shows what the agent is doing', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 700 })
  await page.goto('/lounge')
  const talks = page.getByTestId('lounge-talk'), order = () => talks.evaluateAll(list => list.map(talk => talk.querySelector('[data-message]')!.getAttribute('data-message')))
  await expect(page.getByTestId('lounge-stream')).toBeVisible()
  const before = await order()
  await page.locator('[data-message="3"]').hover()
  await page.locator('[data-message="3"]').getByTitle('Yanıtla').click()
  await page.getByLabel('Meydana yaz').fill('kolonlar kesinleşti mi')
  await page.keyboard.press('Enter')
  const mine = page.getByTestId('lounge-message').filter({ hasText: 'kolonlar kesinleşti mi' })
  await expect(mine).toBeInViewport()
  await expect(mine.getByTestId('working-tag')).toContainText('Yatak tipi seçimi')
  await expect(mine.getByTestId('working-tag')).toContainText('komut çalıştırıyor')
  await expect(mine.getByTestId('working-tag')).toBeInViewport()
  expect(await order()).toEqual(before)
  await expect(talks.first()).toContainText('kolonlar kesinleşti mi')
})

test('unseen messages above the screen are reached one by one', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 640 })
  await page.addInitScript(() => localStorage.getItem('agentshell.lounge.seen') ?? localStorage.setItem('agentshell.lounge.seen', '2'))
  await page.goto('/lounge')
  const pill = page.getByRole('button', { name: /yeni mesaj$|yazdı$/ })
  await expect(page.locator('[data-message="10"]')).toBeInViewport()
  await expect(pill).toBeVisible()
  await expect(page.locator('[data-message="3"]')).not.toBeInViewport()
  await pill.click()
  await expect(page.locator('[data-message="3"]')).toBeInViewport()
  while (await pill.count()) await pill.click()
  await expect(page.getByTestId('lounge-count')).toHaveText('3')
})

test('a closed chat is mentioned from the end of the list', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByTestId('closed-chats').getByRole('button', { name: '@Nexo yaz' }).click()
  await expect(page.getByLabel('Meydana yaz')).toHaveValue('@Nexo ')
  await page.getByRole('button', { name: 'Nexo sohbetini listeden çıkar' }).click({ force: true })
  await expect(page.getByTestId('closed-chats')).toHaveCount(0)
})

test('an open chat joins the list with one click', async ({ page }) => {
  await page.goto('/lounge')
  const members = page.getByTestId('lounge-member')
  await expect(members.first()).toBeVisible()
  const before = await members.count()
  await page.getByRole('button', { name: /Sohbet ekle/ }).click()
  await page.getByRole('button', { name: 'Voice Agent ekle' }).click()
  await expect(page.getByTestId('chat-picker').getByText('Voice Agent')).toHaveCount(0)
  await page.getByLabel('Sohbet ara').fill('kupon')
  await expect(page.getByTestId('chat-choice')).toHaveCount(1)
  await page.getByRole('button', { name: 'Listeye dön' }).click()
  await expect(members).toHaveCount(before + 1)
})

test('a question is answered with one click and leaves the waiting strip', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByRole('button', { name: '1 soru' }).click()
  const inbox = page.getByTestId('question-inbox')
  await expect(inbox).toContainText('Dosyayı hotel-admin reposuna yazayım mı?')
  await inbox.getByRole('button', { name: 'Evet', exact: true }).click()
  await expect(page.getByTestId('lounge-waiting')).not.toContainText('soru')
  await expect(page.getByTestId('lounge-stream')).toContainText('Cevabın: Evet')
})

test('a message that asks for a new agent opens a filled window and starts it on the click', async ({ page }) => {
  await page.goto('/lounge')
  await page.getByLabel('Meydana yaz').fill('hotel-next-js tarafı için yeni bir ajan lazım')
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Yeni ajan açılsın mı?' })
  await expect(dialog.getByTestId('new-chat-folder')).toHaveValue('/Users/dev/projects/hotel-next-js')
  await dialog.getByRole('button', { name: 'Başlat' }).click()
  await page.getByRole('button', { name: 'Sohbetini aç' }).click()
  await expect(page).toHaveURL(/\/agents\//)
})

// Yapıştırılan görsel gerçek tarayıcının panosundan gelir; sunucunun verdiği dosya burada küçük bir PNG ile taklit edilir.
test('a copied picture is pasted into Meydan, sent and opened large', async ({ page }) => {
  const pixel = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='
  await page.route('**/api/files/**', route => route.fulfill({ contentType: 'image/png', body: Buffer.from(pixel, 'base64') }))
  await page.goto('/lounge')
  await page.evaluate(async data => {
    const blob = await (await fetch(`data:image/png;base64,${data}`)).blob()
    await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })])
  }, pixel)
  await page.getByLabel('Meydana yaz').click()
  await page.keyboard.press('ControlOrMeta+v')
  await expect(page.getByTestId('attachment')).toContainText('image.png')
  await page.getByLabel('Meydana yaz').pressSequentially('bu ekrana bak')
  await page.keyboard.press('Enter')
  const last = page.getByTestId('lounge-message').last()
  await expect(last).toContainText('bu ekrana bak')
  await expect(last).not.toContainText('Ekli dosya')
  await last.getByRole('button', { name: 'image.png görselini büyüt' }).click()
  await expect(page.getByRole('dialog', { name: 'image.png' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog', { name: 'image.png' })).toHaveCount(0)
})

test('the reminder strip in Meydan opens the agenda in place of the agents and leads to the calendar', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/lounge')
  const side = page.getByTestId('lounge-members')
  await expect(side.getByTestId('reminder-strip')).toContainText('HOT-40480 saatlik takip')
  await side.getByTestId('reminder-strip').click()
  const agenda = side.getByTestId('reminder-agenda')
  await expect(agenda.getByTestId('agenda-demo-once')).toContainText('Sohbet kapalı, çalmaz')
  await agenda.getByTestId('agenda-demo-hourly').click()
  await expect(page.getByTestId('alarm-dialog')).toContainText('pipeline')
  await page.keyboard.press('Escape')
  await agenda.getByRole('button', { name: 'Ajan listesine dön' }).click()
  await expect(agenda).toHaveCount(0)
  await side.getByTestId('reminder-strip').click()
  await agenda.getByRole('button', { name: 'Takvimi aç' }).click()
  await expect(page.getByTestId('day-timetable')).toBeVisible()
})
