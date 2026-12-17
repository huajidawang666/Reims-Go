import React, { useEffect, useRef, useState } from 'react'
import { I18nKey, t } from '../../i18n'
import { createVMSettingRequests, type VMSettingState } from '../../lib/vmSettingRequests'
import { Locale, VMDetail } from '../../types'
import { PopupSelect, SetRow } from '../../ui/settings'
import type { ToastInput } from '../../ui/toast'
import { api } from '../../wails'

type VMKeyRemapStatus = Awaited<ReturnType<typeof api.GetVMKeyRemap>>

// Each choice is a set of guest presets, joined with '+'. alt_cmd and
// ctrl_cmd remap the same keys, so they never appear together.
const KEY_REMAP_CHOICES: ReadonlyArray<{ value: string; labelKey: I18nKey }> = [
  { value: '', labelKey: 'keyRemapOff' },
  { value: 'alt_cmd', labelKey: 'keyRemapAltCmd' },
  { value: 'ctrl_cmd', labelKey: 'keyRemapCtrlCmd' },
  { value: 'caps_ctrl', labelKey: 'keyRemapCapsCtrl' },
  { value: 'alt_cmd+caps_ctrl', labelKey: 'keyRemapAltCmdCaps' },
  { value: 'caps_ctrl+ctrl_cmd', labelKey: 'keyRemapCtrlCmdCaps' },
]

/** The VM's guest key remap, refreshed while shown. */
export function useKeyRemap(driverID: string, vm: string, running: boolean, shown: boolean) {
  const key = `${driverID}:${vm}`
  const activeKeyRef = useRef(key)
  activeKeyRef.current = key
  const [state, setState] = useState<VMSettingState<VMKeyRemapStatus>>({ value: null, error: '', busy: false })
  const [requests] = useState(() => createVMSettingRequests<VMKeyRemapStatus>(() => activeKeyRef.current,
    (patch) => setState((s) => ({ ...s, ...patch }))))

  useEffect(() => {
    setState({ value: null, error: '', busy: requests.isWriting(key) })
  }, [key, requests])

  useEffect(() => {
    if (!shown) return
    const { refresh, stop } = requests.watch(key, () => api.GetVMKeyRemap(driverID, vm))
    void refresh()
    const timer = window.setInterval(refresh, 5000)
    return () => { stop(); window.clearInterval(timer) }
  }, [shown, driverID, vm, running, key, requests])

  return {
    ...state,
    write: (presets: string[]) => requests.write(key, () => api.SetVMKeyRemap(driverID, vm, presets)),
  }
}

interface Props {
  locale: Locale
  detail: VMDetail
  state: ReturnType<typeof useKeyRemap>
  disabled: boolean
  isBlocked: () => boolean
  onToast: (toast: ToastInput) => void
}

export const KeyRemapRow: React.FC<Props> = ({ locale, detail, state, disabled, isBlocked, onToast }) => {
  const tr = (k: I18nKey, v?: Record<string, string | number>) => t(locale, k, v)
  const { value: status, error, busy, write } = state
  const current = status ? [...status.presets].sort().join('+') : undefined

  const update = async (next: string) => {
    if (isBlocked() || !status || next === current) return
    if (await write(next ? next.split('+') : [])) onToast({ kind: 'ok', title: tr('keyRemapSaved') })
  }

  let desc: React.ReactNode = tr('keyRemapDesc')
  if (status?.running && status.guest_connected && status.guest_agent_version < status.required_agent_version) {
    desc = <span className="warn-text">{tr(detail.guest_tools_attached ? 'guestTimezoneUpgradeHint' : 'guestTimezoneUpgradeAttachHint', { version: status.required_agent_version })}</span>
  } else if (detail.guest_tools_disabled) {
    desc = <span className="warn-text">{tr('gtStatusOffTip')}</span>
  }

  return (
    <SetRow
      title={tr('keyRemapTitle')}
      desc={desc}
      disabled={!status || busy || disabled}
      error={error || undefined}
      control={
        <PopupSelect
          label={tr('keyRemapTitle')}
          value={current}
          placeholder={tr('guestTimezoneLoading')}
          onChange={update}
          options={KEY_REMAP_CHOICES.map((c) => ({ value: c.value, label: tr(c.labelKey) }))}
        />
      }
    />
  )
}
