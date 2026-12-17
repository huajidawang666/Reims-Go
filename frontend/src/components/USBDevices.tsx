import { useEffect, useRef, useState } from 'react'
import '../i18n/domains/settings.gen'
import { t } from '../i18n'
import type { Locale, USBDeviceList, USBDeviceRow } from '../types'
import { Button } from '../ui/controls'
import { SetGroup, SetRow } from '../ui/settings'
import { api, events } from '../wails'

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
  const [progress, setProgress] = useState('')
  const [returning, setReturning] = useState(false)
  const mounted = useRef(true)
  useEffect(() => {
    mounted.current = true
    return () => { mounted.current = false }
  }, [])

  async function refresh(device?: USBDeviceRow) {
    if (busy) return
    setBusy(true)
    setPending(null)
    setFailed(false)
    try {
      if (device?.status === 'attach') await api.AttachUSBDevice(driverID, name, device.id)
      else if (device?.status === 'release') await api.ReleaseUSBDevice(driverID, name, device.id)
      let list = await api.ListUSBDevices(driverID, name)
      if (device?.status === 'release') {
        // Windows enumerates the device again after UsbDk releases it.
        for (const delay of [500, 1000, 2000, 3000]) {
          if (!mounted.current || list.devices?.some(d => d.model === device.model && d.port === device.port && d.status !== 'release')) break
          setReturning(true)
          await new Promise(resolve => window.setTimeout(resolve, delay))
          if (!mounted.current) return
          list = await api.ListUSBDevices(driverID, name)
        }
      }
      setRows(list.devices ?? [])
      setUnlisted(list.unlisted)
      setUsbdk(list.usbdk)
      setPads(list.touchpads ?? [])
    } catch (err) {
      console.warn('[usb] request failed:', err)
      setRows(null)
      setFailed(true)
    } finally {
      setReturning(false)
      setBusy(false)
    }
  }

  // UsbDk is a system-wide filter driver: installed or removed only on this
  // explicit click, then the list is read again.
  async function driver(install: boolean) {
    if (busy) return
    setBusy(true)
    setDriverError('')
    setProgress(t(locale, 'usbdkDownloading'))
    const off = events.onUsbDkProgress(({ done = 0, total = 0, applying }) => {
      const amount = total > 0 ? Math.min(100, Math.floor(100 * done / total)) + '%' : Math.floor(done / 1024) + ' KiB'
      setProgress(applying ? t(locale, 'usbdkApplying') : t(locale, 'usbdkDownloading') + ' ' + amount)
    })
    try {
      await (install ? api.InstallUsbDk() : api.UninstallUsbDk())
    } catch (err) {
      setDriverError(String(err))
    } finally {
      off()
      setProgress('')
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
      desc={returning ? t(locale, 'usbReturning') : failed ? t(locale, 'usbError') : empty ?? (rows ? t(locale, 'usbPersist') : undefined)}
      control={<Button disabled={busy} onClick={() => refresh()}>{t(locale, 'refresh')}</Button>} />
    {rows && usbdk && <SetRow title={t(locale, 'usbdkTitle')}
      desc={[progress, driverError, t(locale, usbdk.installed ? 'usbdkReady' : 'usbdkMissing'),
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
