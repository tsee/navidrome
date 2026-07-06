import * as React from 'react'
import { render, screen } from '@testing-library/react'
import FederatedServerEdit from './FederatedServerEdit'
import { describe, it, expect, vi } from 'vitest'

// Mock React-Admin
vi.mock('react-admin', () => ({
  Edit: ({ children, title }) => (
    <div data-testid="edit-component">
      {title}
      {children}
    </div>
  ),
  SimpleForm: ({ children }) => (
    <form data-testid="simple-form">{children}</form>
  ),
  TextInput: ({ source }) => <input data-testid={`text-input-${source}`} />,
  DateField: ({ source }) => (
    <div data-testid={`date-field-${source}`}>Date</div>
  ),
  PasswordInput: ({ source }) => (
    <input type="password" data-testid={`password-input-${source}`} />
  ),
  TopToolbar: ({ children }) => <div data-testid="toolbar">{children}</div>,
  required: () => () => null,
  BooleanInput: ({ source }) => (
    <input type="checkbox" data-testid={`checkbox-input-${source}`} />
  ),
  useRecordContext: () => ({
    id: '1',
    name: 'Test Server',
    lastSync: '2023-01-01T12:00:00Z',
    syncStatus: 'success',
    errorMessage: '',
  }),
}))

vi.mock('./SyncButton', () => ({
  __esModule: true,
  default: () => <button data-testid="sync-button">Sync</button>,
}))

vi.mock('@material-ui/core', () => ({
  Typography: ({ children }) => <p>{children}</p>,
  Box: ({ children }) => <div>{children}</div>,
}))

describe('FederatedServerEdit', () => {
  it('should render the federated server edit form', () => {
    render(<FederatedServerEdit id="1" />)

    expect(screen.getByTestId('edit-component')).toBeInTheDocument()
    expect(screen.getByTestId('simple-form')).toBeInTheDocument()
  })

  it('should render text inputs for server details', () => {
    render(<FederatedServerEdit id="1" />)

    expect(screen.getByTestId('text-input-name')).toBeInTheDocument()
    expect(screen.getByTestId('text-input-url')).toBeInTheDocument()
    expect(screen.getByTestId('text-input-username')).toBeInTheDocument()
    expect(screen.getByTestId('password-input-password')).toBeInTheDocument()
  })
})
