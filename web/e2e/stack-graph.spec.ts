import { expect, test } from '@playwright/test'

test('the stack drawer draws the start order as a graph that fits at 1440 px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto('/')
  await page.getByRole('navigation', { name: 'Ana menü' }).getByRole('button', { name: 'Yığınlar', exact: true }).click()
  await page.getByTestId('stack-card-stack-internal').click()
  const graph = page.getByTestId('stack-graph')
  await expect(graph).toBeVisible()
  // Önkoşul yığın, iki üye ve etiketli kenarlar.
  await expect(graph.getByTestId('stack-graph-node-stack-stack-external')).toContainText('External infrastructure')
  await expect(graph.getByTestId('stack-graph-node-cmd-api')).toContainText('Backend API')
  await expect(graph.getByTestId('stack-graph-node-cmd-worker')).toContainText('Notification Worker')
  await expect(graph.getByTestId('stack-graph-label-stack:stack-external-cmd-api')).toHaveText('90 sn')
  await expect(graph.getByTestId('stack-graph-label-cmd-api-cmd-worker')).toHaveText('başlatma · 30 sn')
  // Kenarlar ekran okuyucu listesinde de anlatılır; eski numaralı liste gizli yedek olarak durur.
  await expect(graph.getByTestId('stack-graph-edges').locator('li')).toHaveCount(2)
  await expect(page.getByTestId('stack-flow-list')).toContainText('Backend API')
  // Sayfa yatay taşmaz ve grafik kendi kapsayıcısına sığar.
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  expect(await graph.evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(0)
  // Düğüm odaklanabilir ve Details'e götürür.
  await graph.getByTestId('stack-graph-node-cmd-api').focus()
  await expect(graph.getByTestId('stack-graph-node-cmd-api')).toBeFocused()
  await graph.scrollIntoViewIfNeeded()
  await page.screenshot({ path: '/Users/sezgin.kahraman/AgentShell/.superpowers/sdd/2026-12-09-work-tracking/task-32-graph.png' })
})
