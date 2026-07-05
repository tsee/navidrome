import React from 'react'
import {
  Datagrid,
  List,
  TextField,
  DateField,
  UrlField,
  ChipField,
  BooleanField,
} from 'react-admin'
import { useMediaQuery } from '@material-ui/core'
import SyncButton from './SyncButton'

const FederatedServerList = (props) => {
  const isXsmall = useMediaQuery((theme) => theme.breakpoints.down('xs'))

  return (
    <List
      {...props}
      sort={{ field: 'name', order: 'ASC' }}
      exporter={false}
      bulkActionButtons={false}
    >
      <Datagrid rowClick="edit">
        <TextField source="name" />
        <BooleanField source="enabled" />
        <UrlField source="url" />
        <DateField source="lastSync" showTime />
        <ChipField source="syncStatus" />
        <TextField source="errorMessage" />
        {!isXsmall && <SyncButton />}
      </Datagrid>
    </List>
  )
}

export default FederatedServerList
