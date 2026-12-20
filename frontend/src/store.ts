import { create } from 'zustand'
import { api, AlarmState, CameraStatus } from './api'

interface LiveState {
  alarm: AlarmState | null
  cameras: CameraStatus[]
  offline: boolean
  refresh: () => Promise<void>
}

// Estado ao vivo compartilhado (alarme + câmeras), atualizado por useLive().
export const useLiveStore = create<LiveState>((set) => ({
  alarm: null,
  cameras: [],
  offline: false,
  refresh: () =>
    api.status()
      .then(s => set({ alarm: s.alarm, cameras: s.cameras, offline: false }))
      .catch(() => set({ offline: true })),
}))
