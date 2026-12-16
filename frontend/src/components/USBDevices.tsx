import { useState } from 'react'
import '../i18n/domains/settings.gen'
import { t } from '../i18n'
import type { Locale } from '../types'
import { Button } from '../ui/controls'
import { SetGroup, SetRow } from '../ui/settings'
import { api } from '../wails'

type Device = Record<string, string>

export function USBDevices({ driverID, name, locale }: { driverID: string; name: string; locale: Locale }) {
  const [rows, setRows] = useState<Device[] | null>(null)
  const [pending, setPending] = useState<Device | null>(null)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const [pads, setPads] = useState<string[]>([])

  async function refresh(device?: Device) {
    if (busy) return
    setBusy(true)
    setPending(null)
    setFailed(false)
    try {
      if (device) await api.USBDevices(driverID, name, device.status, device.id, device.token, true)
      const [devices, detected] = await Promise.all([
        api.USBDevices(driverID, name, 'list', '', '', false),
        api.HostTouchpads().catch(() => []),
      ])
      setRows(devices)
      setPads(detected ?? [])
    } catch {
      setRows(null)
      setFailed(true)
    } finally {
      setBusy(false)
    }
  }

  return <SetGroup>
    <SetRow title={t(locale, 'usbTitle')}
      desc={failed ? t(locale, 'usbError') : rows?.length === 0 ? t(locale, 'usbEmpty') : undefined}
      control={<Button disabled={busy} onClick={() => refresh()}>{t(locale, 'refresh')}</Button>} />
    {rows && pads.length > 0 && <SetRow title={t(locale, 'touchpadDetected')} desc={t(locale, 'touchpadHint')}
      control={<span>{pads.join(' · ')}</span>} />}
    {rows?.map(d => {
      const enabled = d.status === 'attach' || d.status === 'release'
      const warning = d.kind === 'storage' ? 'usbDiskWarn' : 'usbWarn'
      const reason = d.status === 'unsupported' ? 'usbUnavailable' : d.status === 'busy' ? 'usbBusy' : 'usbBlocked'
      const note = enabled ? pending === d ? t(locale, warning) : '' : t(locale, reason)
      return <SetRow key={d.id} title={d.name || d.model}
        desc={[d.model, d.class, d.serial, d.port, note].filter(Boolean).join(' · ')}
        control={<>
          {pending === d && <Button onClick={() => setPending(null)}>{t(locale, 'cancel')}</Button>}
          <Button disabled={busy || !enabled} onClick={() => pending === d || (d.status === 'release' && d.kind !== 'storage') ? refresh(d) : setPending(d)}>
            {t(locale, d.status === 'release' ? 'usbRelease' : 'usbAttach')}
          </Button>
        </>} />
    })}
  </SetGroup>
}
