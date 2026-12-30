import { expect, test, type Page } from '@playwright/test'

// showAgents bekleyen izin yüzünden İzinler'de açılan sağ sütunu ajan listesine döndürür.
const showAgents = (page: Page) => page.getByRole('tab', { name: /Ajanlar/ }).click()

test('Meydan shows the stream and members, sends a message and clears the unread count', async ({ page }) => {
  const problems: string[] = []
  page.on('console', entry => { if (entry.type() === 'error') problems.push(entry.text()) })
  await page.addInitScript(() => localStorage.getItem('agentshell.lounge.seen') ?? localStorage.setItem('agentshell.lounge.seen', '2'))
  await page.goto('/')
  await expect(page.getByTestId('lounge-count')).toHaveText('4') // okunmamış cevap ve sıradaki üç iş
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Meydan', exact: true }).click()
  await expect(page).toHaveURL(/\/lounge$/)
  await expect(page.getByTestId('lounge-count')).toHaveText('3') // Slack cevabı, soru kartı ve izin
  await showAgents(page)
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
  await showAgents(page)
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

test('the card at the start of the day does not push the message box down on a low screen', async ({ page }) => {
  await page.clock.setFixedTime(new Date('2026-12-28T09:30:00'))
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.goto('/lounge')
  await expect(page.getByTestId('digest')).toContainText('Seni bekleyen')
  const bottom = async () => { const box = (await page.getByRole('button', { name: 'Gönder', exact: true }).boundingBox())!; return Math.round(box.y + box.height) }
  const withCard = await bottom()
  await page.getByRole('button', { name: 'Özeti kapat' }).click()
  await expect(page.getByTestId('digest')).toHaveCount(0)
  expect(await bottom()).toBe(withCard)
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
  await showAgents(page)
  await page.getByTestId('closed-chats').getByRole('button', { name: '@Nexo yaz' }).click()
  await expect(page.getByLabel('Meydana yaz')).toHaveValue('@Nexo ')
  await page.getByRole('button', { name: 'Nexo sohbetini listeden çıkar' }).click({ force: true })
  await expect(page.getByTestId('closed-chats')).toHaveCount(0)
})

test('an open chat joins the list with one click', async ({ page }) => {
  await page.goto('/lounge')
  await showAgents(page)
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
  await agenda.getByRole('link', { name: 'Takvimi aç' }).click()
  const calendar = page.getByTestId('calendar-dialog')
  await expect(calendar.getByTestId('day-timetable')).toBeVisible()
  await expect(page).toHaveURL(/\/lounge$/)
  // Hatırlatmanın penceresi takvimin üstünde açılır; Escape önce onu, sonra takvimi kapatır.
  await calendar.getByTestId('alarm-demo-hourly').first().click()
  await expect(page.getByTestId('alarm-dialog')).toBeInViewport({ ratio: 1 })
  await page.keyboard.press('Escape')
  await expect(page.getByTestId('alarm-dialog')).toHaveCount(0)
  await expect(calendar).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(calendar).toHaveCount(0)
  await agenda.getByRole('link', { name: 'Takvimi aç' }).click()
  await calendar.getByRole('link', { name: 'Takvimi tam sayfa aç' }).click()
  await expect(calendar).toHaveCount(0)
  await expect(page).toHaveURL(/\/work-items/)
  await expect(page.getByTestId('day-timetable')).toBeVisible()
})

test('an item opened from the calendar in Meydan leads back to the same open calendar', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/lounge')
  const side = page.getByTestId('lounge-members')
  await side.getByTestId('reminder-strip').click()
  await side.getByRole('link', { name: 'Takvimi aç' }).click()
  const calendar = page.getByTestId('calendar-dialog')
  await calendar.getByTestId('day-block').filter({ hasText: 'HOT-' }).last().click()
  await expect(page).toHaveURL(/\/work-items\/HOT-/)
  await expect(calendar).toHaveCount(0)
  const back = page.getByTestId('page-back')
  await expect(back).toContainText('Meydan')
  await back.click()
  await expect(page).toHaveURL(/\/lounge$/)
  await expect(calendar.getByTestId('day-timetable')).toBeVisible()
  await expect(side.getByTestId('reminder-agenda')).toHaveCount(1)
  await expect(back).toHaveCount(0)
})

test('a permission dialog of VS Code is answered in Meydan with one click', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/work-items')
  const nav = page.getByRole('button', { name: 'Meydan', exact: true })
  await expect(nav).toHaveClass(/ask-blink/) // başka sayfadayken de fark edilir
  await nav.click()
  await expect(nav).not.toHaveClass(/ask-blink/)
  const ask = page.getByTestId('approval-inbox').getByTestId('permission-request') // bölme kendiliğinden açılır
  await expect(ask).toContainText('php -l src/Migrations/Version20261224.php')
  await expect(ask).not.toContainText('demo-parola')
  await expect(ask.getByRole('button', { name: "VS Code'da gör" })).toBeVisible()
  await ask.getByRole('button', { name: 'Tamamını göster' }).click()
  await expect(ask).toContainText('demo-parola')
  await page.waitForTimeout(450) // yeni gelen istek ilk anda tık almaz
  await ask.getByRole('button', { name: 'İzin ver' }).click()
  await expect(page.getByRole('button', { name: /1 izin/ })).toHaveCount(0)
  await expect(page.getByTestId('approval-inbox')).toHaveCount(0)
})

test.describe('permission dialog', () => {
  test.use({ storageState: { cookies: [], origins: [] } })

  test('opens on top of any page, goes on to the next request and stays closed after Esc', async ({ page }) => {
    await page.route('**/demoLounge.ts*', async route => {
      const response = await route.fetch()
      await route.fulfill({ response, body: (await response.text()).replace(/requests:\s*\[(?=\{\s*id:\s*["']perm-1)/, "requests: [{ id: 'long', tool: 'Bash', text: Array.from({ length: 80 }, (_, k) => 'docker run php phpunit tests/' + k).join('\\n') }, ") })
    })
    await page.goto('/services')
    const dialog = page.getByTestId('approval-dialog'), allow = dialog.getByRole('button', { name: 'İzin ver' })
    await expect(dialog).toContainText('OTS migration izin istiyor')
    await dialog.getByRole('button', { name: 'Tamamını göster' }).click()
    await expect(allow).toBeInViewport({ ratio: 1 }) // komut kendi kutusunda kayar, düğmeler hep görünür
    await page.waitForTimeout(450)
    await allow.click()
    await expect(dialog).toContainText('Version20261224.php')
    for (let i = 0; i < 12; i++) { // odak arkadaki sayfaya geçmez, ⌘K arkada liste açmaz
      await page.keyboard.press('Shift+Tab')
      expect(await page.evaluate(() => !!document.activeElement?.closest('#root'))).toBe(false)
    }
    await page.keyboard.press('ControlOrMeta+k')
    await expect(page.getByTestId('shortcuts')).toHaveCount(0)
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
    await page.reload()
    await expect(page.getByRole('button', { name: 'Meydan', exact: true })).toHaveClass(/ask-blink/)
    await expect(dialog).toContainText('phpunit tests/0') // demo yenilenince cevaplanan isteği yeniden sorar, kapatılanı sormaz
    await expect(dialog).not.toContainText('toplam')
  })
})

test('the Mac app answers a permission through the panel; other browsers do not get that door', async ({ page }) => {
  const door = () => page.evaluate(() => typeof (window as { agentshellDecide?: unknown }).agentshellDecide)
  await page.goto('/services')
  await expect(page.getByRole('button', { name: 'Meydan', exact: true })).toHaveClass(/ask-blink/)
  expect(await door()).toBe('undefined')
  await page.addInitScript(() => Object.assign(window, { webkit: { messageHandlers: { island: { postMessage: () => undefined } } } }))
  await page.reload()
  await expect.poll(door).toBe('function')
  await page.evaluate(() => (window as unknown as { agentshellDecide(id: string, allow: boolean): Promise<void> }).agentshellDecide('perm-1', true))
  await expect(page.getByRole('button', { name: 'Meydan', exact: true })).not.toHaveClass(/ask-blink/)
})

for (const width of [1440, 800]) {
  test(`long permission requests scroll to their buttons one after another at ${width} px, the page itself stays`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    // Demo verisindeki isteğin önüne uzun komutlu üç istek konur.
    await page.route('**/demoLounge.ts*', async route => {
      const response = await route.fetch(), long = "[1, 2, 3].map(i => ({ id: 'long-' + i, tool: 'Bash', text: Array.from({ length: 30 }, (_, k) => 'docker run php phpunit tests/' + i + '_' + k).join('\\n') }))"
      await route.fulfill({ response, body: (await response.text()).replace(/requests:\s*\[(?=\{\s*id:\s*["']perm-1)/, `requests: [...${long}, `) })
    })
    await page.goto('/lounge')
    await expect(page.getByTestId('approval-dialog')).toBeVisible()
    await page.keyboard.press('Escape')
    const allow = page.getByTestId('approval-inbox').getByTestId('permission-request').getByRole('button', { name: 'İzin ver' })
    for (const left of [4, 3, 2]) {
      await expect(allow).toHaveCount(left)
      await expect.poll(() => allow.first().evaluate(item => { const at = item.getBoundingClientRect(), box = item.closest('aside')!.getBoundingClientRect(); return at.top >= box.top && at.bottom <= box.bottom })).toBe(true)
      expect(await page.evaluate(() => window.scrollY)).toBe(0)
      await page.waitForTimeout(450)
      await allow.first().dispatchEvent('click') // click() sayfayı kendisi kaydırabilir
    }
  })
}

for (const width of [1440, 390]) {
  test(`merge requests that wait for the user have their own tab at ${width} px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 })
    await page.route('**/demoLounge.ts*', async route => {
      const response = await route.fetch(), list = "[1, 2].map(n => ({ url: 'https://git.example.com/' + n, ref: 'hotel!846' + n, title: 'HOT-42155 Desteklenmeyen dil kodu girişte temizlenir', author: 'ekip', sha: 'a', score: 'A 98/100', note: 'Onaylanabilir.', approvals: 1, at: new Date().toISOString(), checked_at: new Date().toISOString() }))"
      await route.fulfill({ response, body: (await response.text()).replace(/demoReviews = \(\)(: Review\[\])? => \[\]/, `demoReviews = () => ${list}`) })
    })
    await page.goto('/lounge?reviews=1')
    const inbox = page.getByTestId('review-inbox')
    await expect(inbox.getByTestId('review-hotel!8461')).toBeVisible()
    await expect(page).toHaveURL(/\/lounge$/)
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
    const tabs = page.getByRole('tablist', { name: 'Sağ sütun' })
    expect(await tabs.evaluate(item => item.scrollWidth <= item.clientWidth + 1)).toBe(true)
    if (width === 1440) await page.screenshot({ path: 'test-results/mr-sekmesi.png' })
    await page.waitForTimeout(450)
    await inbox.getByTestId('review-hotel!8461').getByRole('button', { name: 'Baktım' }).click()
    await expect(inbox.getByTestId('review-hotel!8461')).toHaveCount(0)
    await expect(tabs.getByRole('tab', { name: /^MR\s*1$/ })).toBeVisible()
  })
}

test('an own reminder is set from one sentence in Meydan and shows on the calendar', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/lounge')
  await page.getByTestId('reminder-strip').click()
  const agenda = page.getByTestId('reminder-agenda')
  await agenda.getByLabel('Bana hatırlat').fill('5 dk sonra ürün ekibine dön')
  await expect(agenda.getByRole('status')).toContainText('ürün ekibine dön')
  await page.keyboard.press('Enter')
  await expect(agenda.getByLabel('Bana hatırlat')).toHaveValue('')
  await expect(agenda.getByTestId('agenda-benim-1')).toContainText('ürün ekibine dön')
  await agenda.getByRole('link', { name: 'Takvimi aç' }).click()
  await page.getByTestId('alarm-benim-1').click()
  await page.getByTestId('alarm-dialog').getByRole('button', { name: 'Vazgeç' }).click()
  await expect(page.getByTestId('alarm-benim-1')).toHaveCount(0)
})

test('a picture pasted into the answer of a question stays in that answer, and a page is saved as a PDF', async ({ page }) => {
  await page.goto('/lounge')
  const card = page.getByLabel('Meydan sohbeti').getByTestId(/^question-actions-/).first() // sohbet alanı yapıştırmayı kendisi de dinler
  await card.getByRole('button', { name: 'Yaz', exact: true }).click()
  await card.getByLabel('Cevabın').evaluate(box => {
    const data = new DataTransfer()
    data.items.add(new File([new Uint8Array([1])], 'ekran.png', { type: 'image/png' }))
    box.dispatchEvent(new ClipboardEvent('paste', { clipboardData: data, bubbles: true, cancelable: true }))
  })
  await expect(card.getByTestId('attachment')).toHaveCount(1)
  await expect(page.getByTestId('attachment')).toHaveCount(1)
  await card.getByLabel('Cevabı gönder').click()
  await expect(page.getByText('Cevabın: ekran.png').first()).toBeVisible()
  await page.getByTestId('page-card').first().click()
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'PDF indir' }).click()
  expect((await download).suggestedFilename()).toBe('sayfa.pdf')
})

test('a talk that was looked at moves to Bakılanlar and comes back', async ({ page }) => {
  await page.goto('/lounge')
  const line = page.getByTestId('lounge-message').filter({ hasText: 'kimsenin reposuna dokunmuyorum' })
  await line.hover()
  await line.getByRole('button', { name: 'Bakıldı' }).click()
  await expect(line).toHaveCount(0)
  await page.getByRole('button', { name: 'Bakılanlar (1)' }).click()
  const done = page.getByTestId('lounge-done')
  await expect(done).toContainText('kimsenin reposuna dokunmuyorum')
  await done.getByRole('button', { name: 'Akışa geri al' }).click()
  await page.keyboard.press('Escape')
  await expect(line).toBeVisible()
})
