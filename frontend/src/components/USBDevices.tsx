import { useState } from 'react'
import '../i18n/domains/settings.gen'
import { t } from '../i18n'
import type { Locale, USBDeviceList, USBDeviceRow } from '../types'
import { Button } from '../ui/controls'
import { SetGroup, SetRow } from '../ui/settings'
import { api } from '../wails'

// Why a row's button is disabled; anything unlisted is a generic block.
const BLOCK_REASONS: Partial<Record<USBDeviceRow['status'], 'usbUnavailable' | 'usbUnopenable' | 'usbLastInput' | 'usbMounted'>> = {
  unsupported: 'usbUnavailable',
  unopenable: 'usbUnopenable',
  lastInput: 'usbLastInput',
  mounted: 'usbMounted',
}

export function USBDevices({ driverID, name, locale }: { driverID: string; name: string; locale: Locale }) {
  const [rows, setRows] = useState<USBDeviceRow[] | null>(null)
  const [pending, setPending] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const [unlisted, setUnlisted] = useState('')
  const [usbdk, setUsbdk] = useState<USBDeviceList['usbdk'] | null>(null)
  const [driverError, setDriverError] = useState('')
  const [pads, setPads] = useState<string[]>([])

  async function refresh(device?: USBDeviceRow) {
    if (busy) return
    setBusy(true)
    setPending(null)
    setFailed(false)
    try {
      if (device?.status === 'attach') await api.AttachUSBDevice(driverID, name, device.id)
      else if (device?.status === 'release') await api.ReleaseUSBDevice(driverID, name, device.id)
      const list = await api.ListUSBDevices(driverID, name)
      setRows(list.devices ?? [])
      setUnlisted(list.unlisted)
      setUsbdk(list.usbdk)
      setPads(list.touchpads ?? [])
    } catch (err) {
      console.warn('[usb] request failed:', err)
      setRows(null)
      setFailed(true)
    } finally {
      setBusy(false)
    }
  }

  // UsbDk is a system-wide filter driver: installed or removed only on this
  // explicit click, then the list is read again.
  async function driver(install: boolean) {
    if (busy) return
    setBusy(true)
    setDriverError('')
    try {
      await (install ? api.InstallUsbDk() : api.UninstallUsbDk())
    } catch (err) {
      setDriverError(String(err))
    } finally {
      setBusy(false)
    }
    await refresh()
  }

  // Attaching anything, or releasing storage the guest may still be writing,
  // needs a second click after the warning is shown.
  function needsConfirm(d: USBDeviceRow) {
    return d.status === 'attach' || d.kind === 'storage'
  }

  const empty = rows?.length === 0 ? unlisted || t(locale, 'usbEmpty') : undefined
  return <SetGroup>
    <SetRow title={t(locale, 'usbTitle')}
      desc={failed ? t(locale, 'usbError') : empty ?? (rows ? t(locale, 'usbPersist') : undefined)}
      control={<Button disabled={busy} onClick={() => refresh()}>{t(locale, 'refresh')}</Button>} />
    {rows && usbdk && <SetRow title={t(locale, 'usbdkTitle')}
      desc={[driverError, t(locale, usbdk.installed ? 'usbdkReady' : 'usbdkMissing'),
        usbdk.hvci ? t(locale, 'usbdkHvci') : ''].filter(Boolean).join(' ')}
      control={<Button disabled={busy} onClick={() => driver(!usbdk.installed)}>
        {t(locale, usbdk.installed ? 'usbdkUninstall' : 'usbdkInstall')}
      </Button>} />}
    {rows && pads.length > 0 && <SetRow title={t(locale, 'touchpadDetected')} desc={t(locale, 'touchpadHint')}
      control={<span>{pads.join(' · ')}</span>} />}
    {rows?.map(d => {
      const enabled = d.status === 'attach' || d.status === 'release'
      const confirming = pending === d.id
      const warning = d.kind === 'storage' ? 'usbDiskWarn' : 'usbWarn'
      const reason = BLOCK_REASONS[d.status] ?? 'usbBlocked'
      const note = enabled ? confirming ? t(locale, warning) : '' : t(locale, reason)
      return <SetRow key={d.id} title={d.name || d.model}
        desc={[d.model, d.port, note].filter(Boolean).join(' · ')}
        control={<>
          {confirming && <Button onClick={() => setPending(null)}>{t(locale, 'cancel')}</Button>}
          <Button disabled={busy || !enabled}
            onClick={() => confirming || !needsConfirm(d) ? refresh(d) : setPending(d.id)}>
            {t(locale, d.status === 'release' ? 'usbRelease' : 'usbAttach')}
          </Button>
        </>} />
    })}
  </SetGroup>
}
