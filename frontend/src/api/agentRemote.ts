import { apiClient } from './client'

export interface RemoteTurnProcessItem {
  kind: 'thinking' | 'narration' | 'tool' | string
  title: string
  detail?: string
  status?: string
}

export interface RemoteTurnSummary {
  id: string
  role: 'user' | 'assistant' | string
  content: string
  status?: string
  error?: string
  created_at: number
  process_items?: RemoteTurnProcessItem[]
}

export interface RemoteSessionSnapshot {
  session_id: string
  title: string
  workspace_dir?: string
  status: 'idle' | 'running' | 'needs_approval' | 'unread' | string
  updated_at: number
  active_turn_preview?: string
  turns?: RemoteTurnSummary[]
}

export interface RemoteProjectSnapshot {
  path: string
  name: string
  is_default?: boolean
  pinned?: boolean
  session_count: number
  running_session_count: number
  task_count: number
  enabled_task_count: number
  last_activity_at?: number
}

export interface RemoteTaskSnapshot {
  id: string
  name: string
  prompt?: string
  workspace_dir?: string
  schedule_kind?: 'interval' | 'daily' | 'weekly' | 'manual' | string
  interval_minutes?: number
  daily_time?: string
  weekly_day?: number
  enabled: boolean
  read_only?: boolean
  last_status?: 'running' | 'success' | 'error' | string
  last_run_at?: number
  next_run_at?: number
}

export interface RemotePendingApproval {
  request_id: string
  session_id: string
  method: 'confirm' | 'select' | 'input' | 'editor' | string
  title: string
  message?: string
  options?: string[]
  placeholder?: string
  created_at: number
}

export interface RemoteDeviceSnapshot {
  device_id: string
  device_name?: string
  os?: string
  arch?: string
  app_version?: string
  online: boolean
  updated_at: number
  active_session_id?: string
  default_workspace_dir?: string
  projects: RemoteProjectSnapshot[]
  tasks: RemoteTaskSnapshot[]
  sessions: RemoteSessionSnapshot[]
  pending_approvals: RemotePendingApproval[]
}

export interface RemoteCommandPayload {
  device_id: string
  session_id?: string
  workspace_dir?: string
  task_id?: string
  type: 'prompt' | 'abort' | 'resolve_ui' | 'new_session' | 'run_task'
  text?: string
  mode?: 'queue' | 'steer'
  request_id?: string
  confirmed?: boolean
  value?: string
  cancelled?: boolean
}

export const agentRemoteAPI = {
  async listDevices() {
    const res = await apiClient.get<{ devices: RemoteDeviceSnapshot[] }>('/agent/sync/devices')
    return res.data.devices || []
  },
  async dispatchCommand(payload: RemoteCommandPayload) {
    return (await apiClient.post('/agent/sync/commands', payload)).data
  },
  async renameDevice(deviceId: string, deviceName: string) {
    return (await apiClient.patch(`/agent/devices/${encodeURIComponent(deviceId)}`, { device_name: deviceName })).data
  },
  async deleteDevice(deviceId: string) {
    return (await apiClient.delete(`/agent/devices/${encodeURIComponent(deviceId)}`)).data
  },
  buildWebSocketUrl(token: string) {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    return `${proto}//${window.location.host}/api/v1/agent/ws?role=mobile&token=${encodeURIComponent(token)}`
  }
}
