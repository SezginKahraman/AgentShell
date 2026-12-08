import { describe, expect, it } from 'vitest'
import { DemoApi } from './demo'

describe('DemoApi', () => {
  it('keeps demo actions isolated and updates command state', async () => {
    const api = new DemoApi()
    await api.commandAction('cmd-worker', 'start')
    let snapshot = await api.getSnapshot()
    expect(snapshot.commands.find(command => command.id === 'cmd-worker')?.status).toBe('running')
    await api.commandAction('cmd-worker', 'stop')
    snapshot = await api.getSnapshot()
    expect(snapshot.commands.find(command => command.id === 'cmd-worker')?.status).toBe('stopped')
  })

  it('starts, stops and restarts stacks', async () => {
    const api = new DemoApi()
    await api.stackAction('stack-internal', 'stop')
    expect((await api.getSnapshot()).stacks[0].running_count).toBe(0)
    await api.stackAction('stack-internal', 'restart')
    const stack = (await api.getSnapshot()).stacks[0]
    expect(stack.status).toBe('running')
    expect(stack.running_count).toBe(stack.total_count)
  })

  it('asks before starting prerequisite stacks', async () => {
    const api = new DemoApi()
    await api.stackAction('stack-external', 'stop')
    await expect(api.stackAction('stack-internal', 'start')).rejects.toMatchObject({ status: 409 })
    await api.stackAction('stack-internal', 'start', undefined, undefined, true)
    const snapshot = await api.getSnapshot()
    expect(snapshot.stacks.find(stack => stack.id === 'stack-external')?.status).toBe('running')
    expect(snapshot.stacks.find(stack => stack.id === 'stack-internal')?.status).toBe('running')
  })

  it('uses copyable non-http addresses and provides log content', async () => {
    const snapshot = await apiSnapshot()
    expect(snapshot.ports.some(port => port.port === 5432 && port.protocol === 'tcp')).toBe(true)
    expect((await new DemoApi().getLogs('run-api')).content).toContain('server listening')
  })

  it('reports no MCP clients unless a real lease exists', async () => {
    const runtime = await new DemoApi().getRuntime()
    expect(runtime.mcp).toEqual({ count: 0, clients: [] })
    expect(runtime.instance_id).toBe('demo-browser-runtime')
  })

  it('promotes history without selecting observed ports and reuses its fingerprint', async () => {
    const api = new DemoApi()
    const created = await api.promoteRun('hist-build', { name: 'Release build', project_id: 'project-web', kind: 'task', favorite: true })
    expect(created.action).toBe('created')
    expect(created.command.expected_ports).toEqual([])
    expect(created.command.created_from_run_id).toBe('hist-build')
    const reused = await api.promoteRun('hist-build', { name: 'Ignored duplicate' })
    expect(reused.action).toBe('reused')
    expect(reused.command.id).toBe(created.command.id)
  })

  it('creates collections and toggles favorites', async () => {
    const api = new DemoApi()
    const project = await api.createProject({ name: 'Payments', root_path: '/projects/payments' })
    expect((await api.getSnapshot()).projects.some(item => item.id === project.id)).toBe(true)
    const collection = await api.createCollection({ name: 'Deploy', project_id: project.id })
    expect((await api.getSnapshot()).collections.some(item => item.id === collection.id)).toBe(true)
    await api.updateCommand('cmd-worker', { favorite: true })
    expect((await api.getSnapshot()).commands.find(item => item.id === 'cmd-worker')?.favorite).toBe(true)
  })

  it('creates, updates and deletes check definitions without running them', async () => {
    const api = new DemoApi()
    const created = await api.createCheck({ owner_type: 'stack', owner_id: 'stack-internal', name: 'Draft health', kind: 'http', http_method: 'GET', http_url: 'http://127.0.0.1:8080/ready', http_scope: 'local', timeout_ms: 5000, trigger: 'manual' })
    expect(created.last_run).toBeUndefined()
    const updated = await api.updateCheck(created.id, { name: 'Saved health', body_contains: 'ready' })
    expect(updated.name).toBe('Saved health')
    expect(updated.body_contains).toBe('ready')
    await api.deleteCheck(created.id)
    expect((await api.getSnapshot()).checks.some(item => item.id === created.id)).toBe(false)
  })

  it('runs a linked check against the request response and evaluates field assertions', async () => {
    const api = new DemoApi()
    await api.sendHTTPRequest('http-health')
    const passing = await api.createCheck({ owner_type: 'stack', owner_id: 'stack-internal', name: 'Linked health', kind: 'http', http_request_id: 'http-health', expected_status: [200], assertions: [{ path: 'status', op: 'not_empty' }], trigger: 'manual' })
    const ok = await api.runCheck(passing.id)
    expect(ok.status).toBe('completed')
    expect((await api.getLogs(ok.id)).content).toContain('✓ status not_empty')
    const failing = await api.createCheck({ owner_type: 'stack', owner_id: 'stack-internal', name: 'Broken linked', kind: 'http', http_request_id: 'http-health', assertions: [{ path: 'hotels[0].final_rate', op: 'not_empty' }], trigger: 'manual' })
    const bad = await api.runCheck(failing.id)
    expect(bad.status).toBe('failed')
    expect((await api.getLogs(bad.id)).content).toContain('✗ hotels[0].final_rate not_empty: path not found')
    const orphan = await api.createCheck({ owner_type: 'stack', owner_id: 'stack-internal', name: 'Orphan', kind: 'http', http_request_id: 'gone', trigger: 'manual' })
    const missing = await api.runCheck(orphan.id)
    expect(missing.status).toBe('failed')
    expect((await api.getLogs(missing.id)).content).toContain('linked HTTP request no longer exists')
  })

  it('compares one request across two profiles without touching last_result', async () => {
    const api = new DemoApi()
    const before = (await api.getSnapshot()).http_collections?.[0]?.requests?.[0]?.last_result
    const result = await api.compareHTTPRequest('http-health', ['local', 'prod'])
    expect(result.left).toMatchObject({ environment: 'local', host: '127.0.0.1:8080', status: 200 })
    expect(result.right).toMatchObject({ environment: 'prod', host: 'api.example.com', status: 200 })
    expect(result.diff?.entries.some(entry => entry.path === 'hotels[0].final_rate' && entry.kind === 'changed')).toBe(true)
    expect((await api.getSnapshot()).http_collections?.[0]?.requests?.[0]?.last_result).toEqual(before)
    await expect(api.compareHTTPRequest('http-health', ['local', 'local'])).rejects.toThrow(/two different/)
    await expect(api.compareHTTPRequest('http-health', ['local', 'qa'])).rejects.toThrow(/two different/)
    const post = await api.createHTTPRequest({ collection_id: 'http-hotel', name: 'Create', method: 'POST', url: '{{API_URL}}/v1/hotels' })
    await expect(api.compareHTTPRequest(post.id, ['local', 'prod'])).rejects.toThrow(/confirm_unsafe/)
    expect((await api.compareHTTPRequest(post.id, ['local', 'prod'], true)).method).toBe('POST')
  })

  it('sends an HTTP collection request with interpolated stack environment', async () => {
    const api = new DemoApi()
    const sent = await api.sendHTTPRequest('http-health')
    expect(sent.last_result?.url).toBe('http://127.0.0.1:8080/health')
    expect(sent.last_result?.environment).toBe('local')
    expect(sent.last_result?.body).toContain('ok')
    expect(sent.last_result?.headers?.['Content-Type']).toBe('application/json')
    const overlay = await api.sendHTTPRequest('http-health', { body: '{"probe":1}' })
    expect(overlay.body ?? '').toBe('')
    expect((await api.getSnapshot()).http_collections?.find(item => item.id === 'http-hotel')?.requests?.[0]?.body ?? '').toBe('')
  })

  it('imports curl into an HTTP collection and rewrites the origin', async () => {
    const api = new DemoApi()
    const imported = await api.importHTTPRequest('http-hotel', "curl -X POST 'http://127.0.0.1:8080/v1/hotels' -H 'Content-Type: application/json' --data-raw '{\"city\":\"IST\"}'")
    expect(imported.method).toBe('POST')
    expect(imported.url).toBe('{{API_URL}}/v1/hotels')
    expect(imported.body).toBe('{"city":"IST"}')
  })

  it('exports an HTTP collection and imports a Postman collection', async () => {
    const api = new DemoApi()
    const exported = await api.exportHTTPCollection('http-hotel')
    expect(exported.info.schema).toBe('https://schema.getpostman.com/json/collection/v2.1.0/collection.json')
    expect(exported.item.some(item => item.name === 'Health')).toBe(true)
    expect(JSON.stringify(exported)).not.toContain('http-hotel')

    const roundTrip = await api.importHTTPCollection(exported)
    expect(roundTrip.requests?.find(item => item.name === 'Health')?.timeout_ms).toBe(5000)

    const imported = await api.importHTTPCollection({
      info: {
        name: 'Hotel Ads',
        schema: 'https://schema.getpostman.com/json/collection/v2.1.0/collection.json',
      },
      item: [{
        name: 'Auth',
        item: [{
          name: 'Login',
          request: { method: 'POST', url: { raw: '{{API_URL}}/login' } },
        }],
      }],
    })
    expect(imported.id).not.toBe('http-hotel')
    expect(imported.name).toBe('Hotel Ads')
    expect(imported.requests?.[0]?.name).toBe('Auth / Login')
    expect(imported.requests?.[0]?.url).toBe('{{API_URL}}/login')
  })

  it('records every HTTP send in a history capped by the workspace limit and compares two entries', async () => {
    const api = new DemoApi()
    expect((await api.getSettings()).http_history_limit).toBe(5)
    await expect(api.updateSettings({ http_history_limit: 0 })).rejects.toThrow(/between 1 and 50/)
    await expect(api.updateSettings({ http_history_limit: 51 })).rejects.toThrow(/between 1 and 50/)
    expect((await api.updateSettings({ http_history_limit: 2 })).http_history_limit).toBe(2)

    for (let i = 0; i < 3; i += 1) await api.sendHTTPRequest('http-health')
    const list = await api.listHTTPHistory('http-health')
    expect(list).toHaveLength(2)
    expect(new Date(list[0].created_at).getTime()).toBeGreaterThanOrEqual(new Date(list[1].created_at).getTime())
    expect(list[0]).toMatchObject({ status: 200, method: 'GET', environment: 'local' })
    expect(list[0].body).toBeUndefined()

    const entry = await api.getHTTPHistoryEntry('http-health', list[0].id)
    expect(entry.body).toContain('"sequence"')
    const result = await api.compareHTTPHistory('http-health', list[1].id, list[0].id)
    expect(result.diff?.entries.some(item => item.path === 'sequence' && item.kind === 'changed')).toBe(true)
    expect(result.left.sent_at).toBe(list[1].created_at)
    expect(result.right.sent_at).toBe(list[0].created_at)
    await expect(api.getHTTPHistoryEntry('http-health', 'nope')).rejects.toMatchObject({ status: 404 })
    await expect(api.compareHTTPHistory('http-health', list[0].id, 'nope')).rejects.toMatchObject({ status: 404 })

    const created = await api.createHTTPRequest({ collection_id: 'http-hotel', name: 'Temp', method: 'GET', url: '{{API_URL}}/temp' })
    await api.sendHTTPRequest(created.id)
    expect(await api.listHTTPHistory(created.id)).toHaveLength(1)
    await api.deleteHTTPRequest(created.id)
    await expect(api.listHTTPHistory(created.id)).rejects.toMatchObject({ status: 404 })
    await api.updateSettings({ http_history_limit: 5 })
  })

  it('ships three docker launchers with container state inside one stack', async () => {
    const snapshot = await new DemoApi().getSnapshot()
    const docker = snapshot.commands.filter(command => command.driver === 'docker')
    expect(docker.map(command => command.name).sort()).toEqual(['RabbitMQ', 'Redis', 'Vault'])
    const vault = docker.find(command => command.name === 'Vault')
    expect(vault?.docker?.stop_policy).toBe('keep')
    expect(vault?.containers?.[0]?.health).toBe('healthy')
    const redis = docker.find(command => command.name === 'Redis')
    expect(redis?.containers).toHaveLength(4)
    expect(redis?.containers?.filter(container => container.state === 'exited')).toHaveLength(1)
    expect(redis?.docker_note).toMatch(/^degraded/)
    const rabbit = docker.find(command => command.name === 'RabbitMQ')
    expect(rabbit?.containers?.[0]?.health).toBe('starting')
    const stack = snapshot.stacks.find(item => item.name === 'Docker infrastructure')
    expect(stack?.members?.map(member => member.command_id).sort()).toEqual(docker.map(command => command.id).sort())
  })

  it('reports docker reachability and a fixed compose project', async () => {
    const api = new DemoApi()
    expect(await api.getDockerStatus()).toMatchObject({ reachable: true, checked: true })
    const project = await api.inspectCompose({ cwd: '~/projects/shared' })
    expect(project.name).toBe('shared')
    expect(project.services.map(service => service.name)).toEqual(['mysql', 'redis', 'rabbitmq'])
    expect(project.services.find(service => service.name === 'redis')?.healthcheck).toBe(false)
  })

  it('creates a docker launcher from compose services and recreates it', async () => {
    const api = new DemoApi()
    const created = await api.createCommand({ name: 'Shared MySQL', command: '', cwd: '~/projects/shared', kind: 'service', driver: 'docker', docker: { compose_services: ['mysql'], stop_policy: 'stop' } })
    expect(created.command).toBe('docker: mysql')
    expect(created.docker?.compose_project).toBe('shared')
    expect((await api.getSnapshot()).commands.some(command => command.id === created.id)).toBe(true)
    await api.commandAction(created.id, 'start')
    const started = (await api.getSnapshot()).commands.find(command => command.id === created.id)
    expect(started?.containers?.map(container => container.name)).toEqual(['shared-mysql-1'])
    await api.recreateCommand(created.id)
    expect((await api.getSnapshot()).commands.find(command => command.id === created.id)?.status).toBe('running')
    await expect(api.recreateCommand('cmd-api')).rejects.toThrow(/recreate applies only/)
  })

  it('previews converting an external launcher without applying, then applies it', async () => {
    const api = new DemoApi()
    const preview = await api.convertDocker('cmd-external-infra', true)
    expect(preview.command.driver).toBe('docker')
    expect(preview.command.docker?.compose_services).toEqual(['mysql', 'redis'])
    expect(preview.stack_changes).toEqual([{ stack_id: 'stack-external', stack_name: 'External infrastructure', command_id: 'cmd-external-infra', wait_for_from: 'exit', wait_for_to: 'ready' }])
    expect((await api.getSnapshot()).commands.find(command => command.id === 'cmd-external-infra')?.driver).toBeUndefined()
    await expect(api.convertDocker('cmd-api', true)).rejects.toMatchObject({ status: 422 })

    await api.convertDocker('cmd-external-infra', false)
    const snapshot = await api.getSnapshot()
    const converted = snapshot.commands.find(command => command.id === 'cmd-external-infra')
    expect(converted?.driver).toBe('docker')
    expect(converted?.lifecycle_mode).toBe('managed')
    expect(snapshot.stacks.find(stack => stack.id === 'stack-external')?.members?.[0]?.wait_for).toBe('ready')
    await expect(api.convertDocker('cmd-external-infra', true)).rejects.toMatchObject({ status: 422 })
  })
})

async function apiSnapshot() { return new DemoApi().getSnapshot() }
