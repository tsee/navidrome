import React from 'react'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import SyncButton from './SyncButton'
import { baseUrl } from '../utils'

import { vi } from 'vitest'

// Mock react-admin hooks
vi.mock('react-admin', () => ({
  useNotify: () => vi.fn(),
  useRefresh: () => vi.fn(),
  Button: ({ children, onClick, label }) => (
    <button onClick={onClick} aria-label={label}>
      {children}
    </button>
  ),
}))

describe('SyncButton', () => {
  beforeEach(() => {
    global.fetch = vi.fn(() =>
      Promise.resolve({
        ok: true,
        json: () => Promise.resolve({ status: 'syncing' }),
      })
    )
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('calls the sync endpoint when clicked', async () => {
    const record = { id: 'test-id' }
    
    render(<SyncButton record={record} />)
    
    const button = screen.getByRole('button')
    fireEvent.click(button)

    await waitFor(() => {
      expect(global.fetch).toHaveBeenCalledWith(
        baseUrl('/api/federated_server/test-id/sync'),
        expect.objectContaining({
          method: 'POST',
        })
      )
    })
  })
})
