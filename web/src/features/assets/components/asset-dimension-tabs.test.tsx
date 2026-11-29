import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { userEvent } from 'vitest/browser'
import { AssetDimensionTabs } from './asset-dimension-tabs'

describe('AssetDimensionTabs', () => {
  it('renders primary dimensions with their merged counts', async () => {
    const { getByRole } = await render(
      <AssetDimensionTabs
        active='site'
        counts={{ webapp: 6, subdomain: 3, domain: 2 }}
        onChange={() => undefined}
      />
    )

    await expect
      .element(getByRole('tab', { name: /站点/ }))
      .toHaveTextContent('6')
    await expect
      .element(getByRole('tab', { name: /子域名/ }))
      .toHaveTextContent('5')
  })

  it('reports the clicked primary dimension', async () => {
    const onChange = vi.fn()
    const { getByRole } = await render(
      <AssetDimensionTabs active='site' counts={{}} onChange={onChange} />
    )

    await userEvent.click(getByRole('tab', { name: /端点/ }))
    expect(onChange).toHaveBeenCalledWith('endpoint')
  })

  it('shows the active minor dimension on the 更多 trigger', async () => {
    const { getByRole } = await render(
      <AssetDimensionTabs
        active='wih'
        counts={{ 'dimension:wih': 2 }}
        onChange={() => undefined}
      />
    )

    await expect
      .element(getByRole('button', { name: '更多资产维度' }))
      .toHaveTextContent('WIH')
  })
})
