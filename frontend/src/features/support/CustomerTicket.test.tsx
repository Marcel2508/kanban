// @vitest-environment jsdom
import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { IssuePatch } from '../../api'
import { issueDetail, project, projectData } from '../../test/fixtures'
import { renderWithProviders } from '../../test/render'
import { CustomerProps } from './CustomerTicket'

const Prop = ({ label, children }: { label: string; children: React.ReactNode }) => <div><span>{label}</span>{children}</div>
const data = projectData({
  project: project({ is_support: true }),
  customers: [{ id: 7, name: 'Acme', created_at: '', accounts: [
    { id: 1, name: 'Clara', email: 'clara@acme.test', is_active: true },
    { id: 2, name: 'Tom', email: 'tom@acme.test', is_active: true },
  ] }],
})

describe('customer ticket properties', () => {
  it('ticking contacts quickly keeps every pick', () => {
    const update = vi.fn((_: IssuePatch) => new Promise<void>(() => {})) // never answers: the round trip is slow
    renderWithProviders(<CustomerProps issue={issueDetail({ customer_id: 7, contacts: [] })} data={data} canEdit update={update} Prop={Prop} />)
    fireEvent.click(screen.getByRole('button', { name: 'Contacts' }))
    fireEvent.click(screen.getByRole('option', { name: /Clara/ }))
    fireEvent.click(screen.getByRole('option', { name: /Tom/ }))
    expect(update.mock.calls.map((c) => c[0].contact_ids)).toEqual([[1], [1, 2]])
  })
})
