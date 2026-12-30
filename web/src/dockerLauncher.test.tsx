import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { DockerBanner, DockerHealthBadge, DockerNote, dockerDisplayState } from './dockerLauncher'

afterEach(cleanup)

describe('DockerBanner', () => {
  it('stays hidden until Docker was pinged, and while it is reachable', () => {
    const { container, rerender } = render(<DockerBanner status={{ reachable: false, checked: false }} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<DockerBanner status={{ reachable: true, checked: true }} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<DockerBanner />)
    expect(container).toBeEmptyDOMElement()
  })

  it('names the tried paths once a check found Docker unreachable', () => {
    render(<DockerBanner status={{ reachable: false, checked: true, tried: ['/a/docker.sock', '/b/docker.sock'] }} />)
    expect(screen.getByTestId('docker-banner')).toHaveTextContent("Docker'a ulaşılamıyor (denenen: /a/docker.sock, /b/docker.sock)")
  })
})

describe('dockerDisplayState', () => {
  const base = { status: 'running' as const, containers: [], docker_reachable: true }
  it('turns a running launcher into degraded, restarting, unhealthy or starting from what Docker reports', () => {
    expect(dockerDisplayState({ ...base })).toBe('running')
    expect(dockerDisplayState({ ...base, docker_note: 'degraded: db exited (code 1)' })).toBe('degraded')
    expect(dockerDisplayState({ ...base, docker_note: 'restarting (3)' })).toBe('restarting')
    expect(dockerDisplayState({ ...base, docker_note: 'unhealthy: web' })).toBe('unhealthy')
    expect(dockerDisplayState({ ...base, containers: [{ id: '1', name: 'web', state: 'running', health: 'starting' }] })).toBe('starting')
  })

  it('reports unknown when Docker is unreachable and keeps stopped states as they are', () => {
    expect(dockerDisplayState({ ...base, docker_reachable: false })).toBe('unknown')
    expect(dockerDisplayState({ status: 'stopped', docker_note: 'degraded: x' })).toBe('stopped')
  })
})

describe('DockerHealthBadge and DockerNote', () => {
  it('labels containers without a healthcheck', () => {
    render(<DockerHealthBadge health="none" />)
    expect(screen.getByTestId('docker-health')).toHaveTextContent('Sağlık denetimi yok')
  })

  it('uses amber for degraded notes and blue for adoption notes', () => {
    const { rerender } = render(<DockerNote note="degraded: db exited (code 1)" />)
    expect(screen.getByTestId('docker-note').className).toContain('amber')
    rerender(<DockerNote note="started outside AgentShell" />)
    expect(screen.getByTestId('docker-note').className).toContain('blue')
  })
})
