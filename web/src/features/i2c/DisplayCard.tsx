import { useState } from 'react'
import { useCommandResult, useSendCommand } from '@/api/commands'
import { useDetach, useSendText } from '@/api/i2c'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardDescription, CardHeader, CardPanel, CardTitle } from '@/components/ui/card'
import { cn } from '@/lib/utils'
import { Monitor } from 'lucide-react'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { addrHex, displays, lcdSizes, type Display, type LcdSize } from './chips'
import { bitmap, H, path, W } from './preview'

type Props = { deviceId: string; addr: number; driver: Display; on: boolean; canWrite: boolean }

// The LCD backlight and glass size are remembered per viewer: the device reports neither.
const lightKey = (deviceId: string, addr: number) => `machiotd.lcd-backlight.${deviceId}.${addr}`
const sizeKey = (deviceId: string, addr: number) => `machiotd.lcd-size.${deviceId}.${addr}`
function load(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}
function save(key: string, v: string) {
  try {
    localStorage.setItem(key, v)
  } catch {
    /* per-viewer convenience only */
  }
}
const fit = (ls: string[], s: { lines: number; chars: number }) => Array.from({ length: s.lines }, (_, i) => (ls[i] ?? '').slice(0, s.chars))

/** DisplayCard writes lines to the display at addr; an SSD1306 is previewed in its own font. */
export function DisplayCard({ deviceId, addr, driver, on, canWrite }: Props) {
  const lcd = driver === 'hd44780'
  const [variant, setVariant] = useState<LcdSize>(() => {
    const v = load(sizeKey(deviceId, addr))
    return v && v in lcdSizes ? (v as LcdSize) : '20×4'
  })
  const size = lcd ? { ...displays[driver], ...lcdSizes[variant] } : displays[driver]
  const blank = Array<string>(size.lines).fill('')
  const [lines, setLines] = useState(blank)
  const [last, setLast] = useState('')
  const [light, setLight] = useState(() => load(lightKey(deviceId, addr)) !== 'off')
  const pickSize = (v: LcdSize) => {
    setVariant(v)
    save(sizeKey(deviceId, addr), v)
    setLines(fit(lines, lcdSizes[v]))
  }
  const send = useSendText(deviceId, addr)
  const raw = useSendCommand(deviceId)
  const detach = useDetach(deviceId)
  // ponytail: follows only the last command of a text (two on ESP8266); they run in order on one bus.
  const out = useCommandResult(deviceId, last)
  const write = (ls: string[]) =>
    send.mutate({ lines: ls, ...(lcd && { backlight: light }) }, { onSuccess: (cs) => setLast(cs.at(-1)?.id ?? '') })
  const toggleLight = (v: boolean) => {
    setLight(v)
    save(lightKey(deviceId, addr), v ? 'on' : 'off')
    // EN stays low, so the LCD ignores this write; only P3, the backlight, changes.
    raw.mutate({ name: 'i2c.xfer', args: { a: addr, ops: [{ w: v ? '08' : '00' }] } }, { onSuccess: (c) => setLast(c.id) })
  }
  const busy = !on || send.isPending || raw.isPending || out?.status === 'pending'
  const failed = send.error ?? raw.error ?? detach.error
  const name = `${size.name} ${addrHex(addr)}`
  return (
    <Card role="region" aria-label={name}>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <Monitor aria-hidden className="size-4 text-muted-foreground" />
          {name}
        </CardTitle>
        <CardDescription>{lcd ? `${size.lines} lines of ${size.chars} characters.` : '128×64 OLED, previewed in its own font.'}</CardDescription>
        {canWrite && (
          <CardAction>
            <Button size="sm" variant="destructive-outline" disabled={detach.isPending} onClick={() => detach.mutate(addr)}>
              Detach
            </Button>
          </CardAction>
        )}
      </CardHeader>
      <CardPanel className="space-y-3 text-sm">
        {driver === 'ssd1306' ? (
          <svg role="img" aria-label="Preview" viewBox={`0 0 ${W} ${H}`} shapeRendering="crispEdges" className="w-full max-w-sm rounded-lg ring-4 ring-neutral-800">
            <rect width={W} height={H} fill="black" />
            <path d={path(bitmap(lines))} fill="white" />
          </svg>
        ) : (
          <>
            {/* A look at the LCD, not a pixel preview: it dims with the backlight. */}
            <div
              aria-hidden
              className={cn(
                'w-fit max-w-full overflow-x-auto rounded-lg p-3 font-mono text-sm leading-tight ring-4 ring-neutral-800 transition-colors',
                light ? 'bg-lime-300 text-lime-950' : 'bg-lime-900 text-lime-950/70',
              )}
            >
              {lines.map((l, i) => (
                <div key={i} className="whitespace-pre">
                  {l.padEnd(size.chars, ' ')}
                </div>
              ))}
            </div>
            <div className="flex items-center gap-2">
              <span className="font-medium text-sm">Size</span>
              <div role="group" aria-label="Size" className="flex gap-1">
                {(Object.keys(lcdSizes) as LcdSize[]).map((v) => (
                  <Button key={v} size="xs" variant={v === variant ? 'default' : 'outline'} aria-pressed={v === variant} onClick={() => pickSize(v)}>
                    {v}
                  </Button>
                ))}
              </div>
            </div>
          </>
        )}
        <ol className="space-y-1">
          {lines.map((l, i) => (
            <li key={i} className="flex items-center gap-2">
              <Input
                size="sm"
                className="font-mono"
                aria-label={`Line ${i + 1}`}
                maxLength={size.chars}
                value={l}
                readOnly={!canWrite}
                onChange={(e) => setLines(lines.with(i, e.target.value))}
              />
              <span className="text-muted-foreground w-10 shrink-0 text-right text-xs tabular-nums">{`${l.length}/${size.chars}`}</span>
            </li>
          ))}
        </ol>
        {canWrite && lcd && (
          <label className="flex items-center gap-2">
            <Checkbox checked={light} disabled={busy} onCheckedChange={(v) => toggleLight(v === true)} />
            Backlight
          </label>
        )}
        {canWrite && (
          <div className="flex flex-wrap items-center gap-2 border-t pt-3">
            <Button size="sm" disabled={busy} onClick={() => write(lines)}>
              Show
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={busy}
              onClick={() => {
                setLines(blank)
                write([])
              }}
            >
              Clear display
            </Button>
          </div>
        )}
        {canWrite && !on && <p className="text-muted-foreground">Enable the bus to write to the display.</p>}
        {out?.status === 'pending' && <p className="text-muted-foreground">Sending…</p>}
        {out?.status === 'ok' && <p className="text-muted-foreground">Sent to the display.</p>}
        {out && out.status !== 'pending' && out.status !== 'ok' && (
          <Alert variant="error" role="status">
            <AlertDescription>{`${out.status}: ${out.reason || 'no reason given'}`}</AlertDescription>
          </Alert>
        )}
        {failed && (
          <Alert variant="error">
            <AlertDescription>{failed.message}</AlertDescription>
          </Alert>
        )}
      </CardPanel>
    </Card>
  )
}
