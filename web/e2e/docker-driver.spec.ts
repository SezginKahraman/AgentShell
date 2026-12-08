import { expect, test } from '@playwright/test'

test('docker launcher cards show container state, health and the docker chip', async ({ page }) => {
  await page.goto('/services')
  const redis = page.getByTestId('command-card-cmd-docker-redis')
  await expect(redis).toContainText('degraded')
  await expect(redis.getByTestId('docker-chip-cmd-docker-redis')).toHaveText('docker')
  await expect(redis.locator('[data-testid^="docker-container-"]')).toHaveCount(4)
  await expect(redis.getByTestId('docker-container-shared-redis-sentinel-1')).toContainText('exited')
  await expect(redis.getByTestId('docker-note')).toContainText('degraded: shared-redis-sentinel-1 exited')

  const vault = page.getByTestId('command-card-cmd-docker-vault')
  await expect(vault.getByTestId('docker-container-hotel-vault')).toContainText('healthy')
  await expect(page.getByTestId('command-card-cmd-docker-rabbitmq')).toContainText('starting')
})

test('stopping a keep launcher asks first and cancelling leaves it running', async ({ page }) => {
  await page.goto('/services')
  const vault = page.getByTestId('command-card-cmd-docker-vault')
  await vault.getByTestId('stop-command-cmd-docker-vault').click()
  const dialog = page.getByTestId('keep-stop-dialog')
  await expect(dialog).toContainText('Vault is kept running when stacks stop. Stop it anyway?')
  await dialog.getByRole('button', { name: 'Cancel', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect(vault.getByTestId('stop-command-cmd-docker-vault')).toBeVisible()

  await vault.getByTestId('stop-command-cmd-docker-vault').click()
  await page.getByTestId('confirm-keep-stop').click()
  await expect(vault.getByTestId('start-command-cmd-docker-vault')).toBeVisible()
  await expect(vault.locator('[data-testid^="docker-container-"]')).toHaveCount(0)
})

test('Recreate clears the degraded state and a favorite shows it on the dashboard', async ({ page }) => {
  await page.goto('/services')
  const redis = page.getByTestId('command-card-cmd-docker-redis')
  await redis.getByRole('button', { name: 'Add Redis to favorites' }).click()
  // Demo durumu sayfa yenilenince sıfırlanır; Dashboard'a uygulama içinden geçilir.
  await page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Dashboard', exact: true }).click()
  const quick =page.getByTestId('quick-command-cmd-docker-redis')
  await expect(quick).toContainText('docker')
  await expect(quick).toContainText('degraded')
  await quick.getByTestId('quick-recreate-command-cmd-docker-redis').click()
  await expect(quick).not.toContainText('degraded')
  await expect(quick).toContainText('running')
})

test('stack members show a Docker pill', async ({ page }) => {
  await page.goto('/stacks')
  await expect(page.getByTestId('stack-member-docker-cmd-docker-redis')).toBeVisible()
  await expect(page.getByTestId('stack-member-docker-cmd-api')).toHaveCount(0)
})

test('From compose lists services, flags missing healthchecks and creates a launcher', async ({ page }) => {
  await page.goto('/services')
  await page.getByTestId('new-docker-launcher').click()
  const dialog = page.getByTestId('compose-import-dialog')
  await dialog.getByLabel('Directory').fill('~/projects/shared')
  await page.getByTestId('compose-inspect').click()
  await expect(page.getByTestId('compose-services')).toContainText('redis')
  await expect(page.getByTestId('compose-services').locator('label').filter({ hasText: 'redis' })).toContainText('no healthcheck')
  await expect(page.getByTestId('compose-create')).toBeDisabled()

  await page.getByTestId('compose-service-mysql').check()
  await page.getByTestId('compose-create').click()
  await expect(dialog).toHaveCount(0)
  const created = page.getByTestId(/^command-card-/).filter({ hasText: 'docker: mysql' })
  await expect(created).toHaveCount(1)
  await expect(created.getByTestId(/^docker-chip-/)).toHaveText('docker')
})

test('Convert to Docker driver previews the stack change and Apply turns the chip into docker', async ({ page }) => {
  await page.goto('/services')
  await page.getByTestId('command-card-cmd-external-infra').click()
  await page.getByTestId('convert-docker').click()
  const dialog = page.getByTestId('convert-docker-dialog')
  await expect(dialog).toContainText('Convert Detached infrastructure to the Docker driver?')
  await expect(page.getByTestId('convert-after-command')).toHaveText('docker: mysql, redis')
  await expect(page.getByTestId('convert-stack-changes')).toContainText('External infrastructure: wait_for exit → ready')

  await page.getByTestId('confirm-convert-docker').click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByTestId('command-docker-badge')).toBeVisible()
  await expect(page.getByTestId('convert-docker')).toHaveCount(0)
  await expect(page.getByTestId('docker-chip-cmd-external-infra')).toHaveText('docker')
})
