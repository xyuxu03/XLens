import { describe, expect, it, vi } from 'vitest'
import { render } from 'vitest-browser-react'
import { Button } from '@/components/ui/button'
import { PageHeader } from './page-header'

describe('PageHeader', () => {
  it('renders title, description and actions', async () => {
    const { getByRole, getByText } = await render(
      <PageHeader
        title='Scans'
        description='Run and monitor scan jobs.'
        actions={
          <Button type='button' onClick={vi.fn()}>
            New scan
          </Button>
        }
      />
    )

    await expect
      .element(getByRole('heading', { level: 1, name: 'Scans' }))
      .toBeInTheDocument()
    await expect
      .element(getByText('Run and monitor scan jobs.'))
      .toBeInTheDocument()
    await expect
      .element(getByRole('button', { name: 'New scan' }))
      .toBeInTheDocument()
  })

  it('renders a breadcrumb trail with the current page last', async () => {
    const { getByRole } = await render(
      <PageHeader
        title='Detail'
        breadcrumbs={[
          { label: 'Projects', href: '/projects' },
          { label: 'Acme', href: '/projects/acme' },
          { label: 'Overview' },
        ]}
      />
    )

    const nav = getByRole('navigation', { name: 'Breadcrumb' })
    await expect.element(nav).toBeInTheDocument()
    await expect
      .element(getByRole('link', { name: 'Projects' }))
      .toHaveAttribute('href', '/projects')
    await expect
      .element(getByRole('link', { name: 'Acme' }))
      .toHaveAttribute('href', '/projects/acme')
    await expect
      .element(nav.getByText('Overview'))
      .toHaveAttribute('aria-current', 'page')
  })

  it('renders no breadcrumb nav without breadcrumbs', async () => {
    const { getByRole } = await render(<PageHeader title='Only title' />)

    await expect.element(getByRole('navigation')).not.toBeInTheDocument()
  })

  it('renders children below the header row', async () => {
    const { getByText } = await render(
      <PageHeader title='Scans'>
        <p>Extra content</p>
      </PageHeader>
    )

    await expect.element(getByText('Extra content')).toBeInTheDocument()
  })
})
