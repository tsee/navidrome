import React from 'react'
import {
  Edit,
  SimpleForm,
  TextInput,
  PasswordInput,
  TopToolbar,
  ListButton,
  useRecordContext,
  BooleanInput,
} from 'react-admin'
import { validateRequired } from './federatedServerValidation'
import SyncButton from './SyncButton'
import { Typography, Box } from '@material-ui/core'

const FederatedServerEditActions = ({ basePath, data }) => (
  <TopToolbar>
    <ListButton basePath={basePath} />
    {data && <SyncButton record={data} />}
  </TopToolbar>
)

const FederatedServerEditTitle = ({ record }) => {
  return <span>{record ? `Server "${record.name}"` : ''}</span>
}

const StatusFields = () => {
  const record = useRecordContext()
  if (!record) return null
  return (
    <Box mt={2}>
      <Typography variant="h6" style={{ marginBottom: 8 }}>
        Status
      </Typography>
      <Box display="flex" flexDirection="column" style={{ gap: 8 }}>
        <Box display="flex" alignItems="center">
          <Typography
            variant="body2"
            color="textSecondary"
            style={{ minWidth: 100 }}
          >
            Last Sync:
          </Typography>
          <Typography variant="body2">
            {record.lastSync
              ? new Date(record.lastSync).toLocaleString()
              : 'Never'}
          </Typography>
        </Box>
        <Box display="flex" alignItems="center">
          <Typography
            variant="body2"
            color="textSecondary"
            style={{ minWidth: 100 }}
          >
            Status:
          </Typography>
          <Typography variant="body2" style={{ textTransform: 'capitalize' }}>
            {record.syncStatus || 'Never Synced'}
          </Typography>
        </Box>
        {record.errorMessage && (
          <Box display="flex" alignItems="flex-start">
            <Typography
              variant="body2"
              color="textSecondary"
              style={{ minWidth: 100 }}
            >
              Error:
            </Typography>
            <Typography variant="body2" color="error">
              {record.errorMessage}
            </Typography>
          </Box>
        )}
      </Box>
    </Box>
  )
}

const FederatedServerEdit = (props) => (
  <Edit
    title={<FederatedServerEditTitle />}
    actions={<FederatedServerEditActions />}
    {...props}
  >
    <SimpleForm>
      <TextInput source="name" validate={validateRequired} fullWidth />
      <TextInput
        source="url"
        type="url"
        validate={validateRequired}
        fullWidth
      />
      <TextInput source="username" validate={validateRequired} fullWidth />
      <PasswordInput
        source="password"
        helperText="resources.federated_server.helperTexts.passwordEdit"
        fullWidth
      />
      <BooleanInput source="enabled" />
      <StatusFields />
    </SimpleForm>
  </Edit>
)

export default FederatedServerEdit
