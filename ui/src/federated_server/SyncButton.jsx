import React from 'react'
import { Button, useNotify, useRefresh } from 'react-admin'
import SyncIcon from '@material-ui/icons/Sync'
import { baseUrl } from '../utils'

const SyncButton = ({ record }) => {
  const notify = useNotify()
  const refresh = useRefresh()

  const handleClick = (e) => {
    e.stopPropagation()
    const token = localStorage.getItem('token')
    fetch(baseUrl(`/api/federated_server/${record.id}/sync`), {
      method: 'POST',
      headers: {
        'x-nd-authorization': `Bearer ${token}`,
      },
    })
      .then((res) => {
        if (!res.ok) {
          throw new Error('Sync failed')
        }
        notify('resources.federated_server.action.sync_success', 'info')
        refresh()
      })
      .catch((e) => {
        notify('Error: ' + e.message, 'error')
      })
  }

  return (
    <Button
      label="resources.federated_server.action.sync"
      onClick={handleClick}
    >
      <SyncIcon />
    </Button>
  )
}

export default SyncButton
