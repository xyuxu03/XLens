import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { EvidenceViewer } from './evidence-viewer'

describe('EvidenceViewer', () => {
  it('pretty-prints object evidence as JSON', async () => {
    const { getByText } = await render(
      <EvidenceViewer data={{ host: 'example.com', ports: [80, 443] }} />
    )

    await expect
      .element(getByText(/"host": "example\.com"/))
      .toBeInTheDocument()
    await expect.element(getByText(/"ports": \[/)).toBeInTheDocument()
  })

  it('renders raw strings without creating HTML elements', async () => {
    const { getByText } = await render(
      <EvidenceViewer data='<img src=x onerror=alert(1)>' />
    )

    await expect
      .element(getByText('<img src=x onerror=alert(1)>'))
      .toBeInTheDocument()
    expect(document.querySelector('pre img')).toBeNull()
  })

  it('collapses and expands the evidence body', async () => {
    const { getByRole, getByText } = await render(
      <EvidenceViewer data='secret-payload' defaultCollapsed />
    )

    await expect.element(getByText('secret-payload')).not.toBeInTheDocument()

    await userEvent.click(getByRole('button', { name: 'Show evidence' }))
    await expect.element(getByText('secret-payload')).toBeInTheDocument()

    await userEvent.click(getByRole('button', { name: 'Hide evidence' }))
    await expect.element(getByText('secret-payload')).not.toBeInTheDocument()
  })

  it('keeps the copy control available', async () => {
    const { getByRole } = await render(<EvidenceViewer data='{"a":1}' />)

    await expect
      .element(getByRole('button', { name: 'Copy evidence' }))
      .toBeInTheDocument()
  })
})
