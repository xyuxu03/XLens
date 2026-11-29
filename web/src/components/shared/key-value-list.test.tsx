import { describe, expect, it } from 'vitest'
import { render } from 'vitest-browser-react'
import { KeyValueList } from './key-value-list'

describe('KeyValueList', () => {
  it('renders label and value pairs', async () => {
    const { getByText } = await render(
      <KeyValueList
        items={[
          { id: 'host', label: 'Hostname', value: 'example.com' },
          { id: 'port', label: 'Port', value: 443 },
        ]}
      />
    )

    await expect.element(getByText('Hostname')).toBeInTheDocument()
    await expect.element(getByText('example.com')).toBeInTheDocument()
    await expect.element(getByText('Port')).toBeInTheDocument()
    await expect.element(getByText('443')).toBeInTheDocument()
  })

  it('supports React nodes as values', async () => {
    const { getByText } = await render(
      <KeyValueList
        items={[{ label: 'Status', value: <span>Running</span> }]}
      />
    )

    await expect.element(getByText('Running')).toBeInTheDocument()
  })

  it('renders the empty fallback when there are no items', async () => {
    const { getByText } = await render(
      <KeyValueList items={[]} empty={<p>Nothing to show</p>} />
    )

    await expect.element(getByText('Nothing to show')).toBeInTheDocument()
  })
})
