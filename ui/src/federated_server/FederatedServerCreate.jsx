import React from 'react'
import {
  Create,
  SimpleForm,
  TextInput,
  PasswordInput,
  BooleanInput,
} from 'react-admin'
import { validateRequired } from './federatedServerValidation'

const FederatedServerCreate = (props) => (
  <Create {...props}>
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
        validate={validateRequired}
        helperText="resources.federated_server.helperTexts.password"
        fullWidth
      />
      <BooleanInput source="enabled" defaultValue={true} />
    </SimpleForm>
  </Create>
)

export default FederatedServerCreate
