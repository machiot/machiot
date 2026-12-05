import { useMutation, useQuery, useQueryClient, useSuspenseQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { CircleAlert, CircleCheck, TriangleAlert } from 'lucide-react'
import { useMemo, useRef, useState } from 'react'
import { boardOf } from '@/api/boards'
import { conflicts, defaultRecipe, deployKey, deployQuery, deployRunning, emitsTelem, loopRecipe, startDeploy } from '@/api/deploys'
import { deviceQuery } from '@/api/devices'
import { graphOf, loopKey, loopQuery, putLoop, setLoopRun, type Graph, type Loop, type LoopCheck } from '@/api/loop'
import { hasRole, useOrgId, useSession } from '@/app/session'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DeployProgress } from '@/features/deploys/DeployProgress'
import { cn } from '@/lib/utils'
import { byNode, compileErrors, missingInputs, nodeName, statusOf, type NodeError } from './issues'
import type { Example } from './examples'
import { ExamplesSheet } from './ExamplesSheet'
import { LoopEditor } from './LoopEditor'
import { useLiveValues } from './liveValues'
import { useConfirm } from '@/hooks/use-confirm'
import { fromGraph, loopFile, parseLoopFile, toGraph } from './graph'
import { ParamsPanel } from './Params'

const badgeDot = { success: 'bg-success', warning: 'bg-warning', error: 'bg-destructive', secondary: 'bg-muted-foreground' }

/**
 * LoopPage is the Loop tab: toolbar, banners, problems, the latest deploy, and the graph on the canvas.
 * Save stores the graph; Deploy saves it, then builds it into the device's image and flashes it.
 * Viewers and revoked devices get it read-only.
 */
export function LoopPage({ id }: { id: string }) {
  const orgId = useOrgId()
  const qc = useQueryClient()
  const { data: device } = useSuspenseQuery(deviceQuery(orgId, id))
  const { data: loop } = useSuspenseQuery(loopQuery(orgId, id))
  const { data: last } = useQuery(deployQuery(orgId, id))
  const canEdit = hasRole(useSession(), 'operator') && device.status !== 'revoked'
  const [draft, setDraft] = useState<Graph>()
  const [problems, setProblems] = useState<NodeError[]>([])
  const [result, setResult] = useState<{ ok: string; warnings: string[] }>()
  // An imported file replaces the canvas until the next save stores it (n remounts the editor on each import).
  const [imported, setImported] = useState<{ g: Graph; n: number }>()
  const fileRef = useRef<HTMLInputElement>(null)
  const confirm = useConfirm()
  const shown = imported?.g ?? graphOf(loop) // what the editor was last mounted on
  const g = draft ?? shown
  const name = (node: string) => nodeName(g, node)
  const report = (ok: string, r: Loop | LoopCheck) => setResult({ ok, warnings: (r.warnings ?? []).map((w) => `${name(w.node)}: ${w.msg}`) })

  const save = useMutation({
    mutationFn: async ({ g, dryRun }: { g: Graph; dryRun: boolean }): Promise<Loop | LoopCheck> =>
      dryRun ? putLoop(id, g, true) : putLoop(id, g),
    onSuccess: (r, { dryRun }) => {
      report(dryRun ? `Valid: ${(r as LoopCheck).bytes} bytes` : 'Saved', r)
      if (!dryRun) {
        qc.setQueryData(loopKey(orgId, id), r as Loop)
        setImported(undefined)
      }
    },
    onError: (e) => setProblems(compileErrors(e)),
  })
  // The last deploy's recipe without pins, else standard without pins: a loop build owns the pins.
  const deploy = useMutation({
    mutationFn: async (g: Graph | undefined) => {
      if (g) {
        qc.setQueryData(loopKey(orgId, id), await putLoop(id, g))
        setImported(undefined)
      }
      return startDeploy(id, loopRecipe(defaultRecipe(device.board, last)), true)
    },
    onSuccess: (d) => qc.setQueryData(deployKey(orgId, id), d),
    onError: (e) => setProblems(compileErrors(e)),
  })
  const run = useMutation({
    mutationFn: (on: boolean) => setLoopRun(id, on),
    onSuccess: (l) => qc.setQueryData(loopKey(orgId, id), l),
    onError: (e) => setProblems(compileErrors(e)),
  })
  // The client check runs first; a graph it fails is never sent.
  const send = (then: (g: Graph) => void) => {
    const missing = missingInputs(g)
    setProblems(missing)
    setResult(undefined)
    if (!missing.length) then(g)
  }
  // Export downloads the canvas as it stands, saved or not, in the PUT /loop form.
  const exportLoop = () => {
    const url = URL.createObjectURL(new Blob([JSON.stringify(loopFile(g, device.board), null, 2)], { type: 'application/json' }))
    const a = document.createElement('a')
    a.href = url
    a.download = `${device.name || id}-loop.json`.replace(/[^\w.-]+/g, '_')
    document.body.append(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000) // some browsers fetch the URL after click returns
  }
  // The editor's first onChange is its start graph through toGraph, so the start goes through it too before comparing.
  const edited = () => {
    const s = fromGraph(shown)
    return !!draft && JSON.stringify(draft) !== JSON.stringify(toGraph(s.nodes, s.edges))
  }
  const importLoop = async (file: File | undefined) => {
    if (!file) return
    let f: ReturnType<typeof parseLoopFile>
    try {
      f = parseLoopFile(await file.text())
    } catch (e) {
      setResult(undefined)
      setProblems([{ msg: e instanceof Error ? e.message : String(e) }])
      return
    }
    const other = f.board && f.board !== device.board
    await load(f.graph, file.name, 'Import', `Imported ${file.name}. Save or deploy to keep it.`,
      other ? [`This file was made for ${boardOf(f.board!)?.name ?? f.board}. Validate it to check its pins on this board.`] : [])
  }
  const pickExample = ({ title, todo }: Example, eg: Graph) => {
    const pins = eg.nodes.filter((n) => typeof n.params?.pin === 'number').map((n) => `${n.label ?? n.id} on ${pinLabel(Number(n.params!.pin))}`)
    void load(eg, `the ${title} example`, 'Use example', `Loaded the ${title} example. Save or deploy to keep it.`,
      [...(todo ? [todo] : []), ...(pins.length ? [`Check your wiring: ${pins.join(', ')}.`] : [])])
  }
  // load puts g on the canvas in place of what is there, asking first if that has unsaved changes.
  const load = async (lg: Graph, what: string, action: string, ok: string, warnings: string[]) => {
    const go = !edited() || (await confirm.ask({
      title: 'Replace your unsaved changes?',
      description: `The canvas has changes that are not saved. Loading ${what} replaces them.`,
      action,
      destructive: true,
    }))
    if (!go) return
    setImported((i) => ({ g: lg, n: (i?.n ?? 0) + 1 }))
    setProblems([])
    setResult({ ok, warnings })
  }
  const pinLabel = (p: number) => boardOf(device.board)?.pins.find((b) => b.p === p)?.label ?? `GPIO ${p}`
  const busy = save.isPending || deploy.isPending
  const status = statusOf(loop)
  const values = useLiveValues(id, loop, boardOf(device.board))
  const legacy = loop?.reported_state === 'legacy'
  // Run/stop needs a loop image that reports; VM firmware has none until it is rebuilt, so it shows Run, disabled.
  const running = !!loop?.run && !legacy
  const canRun = !!loop && (loop.reported_state === 'run' || loop.reported_state === 'stop' || loop.reported_state === 'fault')
  // The server refuses a loop that emits telemetry into a build with telem off (checkEmits). Deploy builds the draft,
  // Rebuild the saved loop; neither turns telem on here: the Firmware tab does.
  const recipe = loopRecipe(defaultRecipe(device.board, last))
  const deployBad = conflicts(recipe, true, emitsTelem(g))
  const rebuildBad = conflicts(recipe, true, emitsTelem(graphOf(loop)))
  const blocked = [...new Set([...deployBad, ...rebuildBad])]

  const errors = useMemo(() => byNode(problems), [problems])
  return (
    <div className="space-y-3">
      {confirm.dialog}
      <div role="toolbar" aria-label="Loop" className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-2xl border bg-card p-3">
        <div className="flex flex-wrap items-center gap-3">
          {/* No confirmation: Stop puts the outputs at their fail-safe values; Run starts it again. */}
          {canEdit && (
            <Button size="sm" variant="outline" disabled={!canRun || run.isPending} onClick={() => run.mutate(!running)}>
              {running ? 'Stop' : 'Run'}
            </Button>
          )}
          {status && (
            <Badge variant={status.tone} size="lg" aria-label="Status">
              <span aria-hidden className={cn('size-1.5 rounded-full', badgeDot[status.tone])} />
              {status.text}
            </Badge>
          )}
          {!loop && <p className="text-muted-foreground text-xs">Nothing saved yet. Build a loop below, then deploy it.</p>}
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="ghost" disabled={!g.nodes.length} onClick={exportLoop}>
            Export
          </Button>
          {canEdit && (
            <>
              <ExamplesSheet board={boardOf(device.board)} disabled={busy} onPick={pickExample} />
              <Button variant="ghost" disabled={busy} onClick={() => fileRef.current?.click()}>
                Import
              </Button>
              <input
                ref={fileRef}
                type="file"
                accept=".json,application/json"
                aria-label="Loop file"
                className="hidden"
                onChange={(e) => {
                  void importLoop(e.target.files?.[0])
                  e.target.value = '' // the same file can be picked again
                }}
              />
              <Button variant="outline" disabled={busy} onClick={() => send((g) => save.mutate({ g, dryRun: true }))}>
                Validate
              </Button>
              <Button variant="outline" disabled={busy} onClick={() => send((g) => save.mutate({ g, dryRun: false }))}>
                Save
              </Button>
              <Button disabled={busy || deployBad.length > 0} onClick={() => send((g) => deploy.mutate(g))}>
                Deploy
              </Button>
            </>
          )}
        </div>
      </div>
      {legacy && (
        <Alert variant="warning" role="status" aria-label="Redeploy">
          <TriangleAlert />
          <AlertTitle>Redeploy needed</AlertTitle>
          <AlertDescription>
            <p>This device runs the old loop VM firmware, which no longer gets loops. Build its saved loop into its firmware to run it again.</p>
            {canEdit && (
              <Button size="sm" className="mt-2" disabled={busy || rebuildBad.length > 0} onClick={() => deploy.mutate(undefined)}>
                Rebuild and flash
              </Button>
            )}
          </AlertDescription>
        </Alert>
      )}
      {!legacy && loop?.firmware_id === null && loop.reported_id !== '' && (
        <Alert variant="info" role="status" aria-label="Edited">
          <AlertDescription>Edited since last deploy: the device runs the loop it was last built with. Deploy to build this one in.</AlertDescription>
        </Alert>
      )}
      {canEdit && blocked.length > 0 && (
        <Alert variant="error">
          <CircleAlert />
          <AlertDescription>
            <ul aria-label="Conflicts" className="space-y-0.5">
              {blocked.map((m) => (
                <li key={m}>{m}</li>
              ))}
            </ul>
            <Link to="/devices/$id/firmware" params={{ id }} className="mt-1 inline-block underline underline-offset-4">
              Fix it in the Firmware tab
            </Link>
          </AlertDescription>
        </Alert>
      )}
      {problems.length > 0 && (
        <Alert variant="error">
          <CircleAlert />
          <AlertTitle>{problems.length === 1 ? '1 problem to fix' : `${problems.length} problems to fix`}</AlertTitle>
          <AlertDescription>
            <ul aria-label="Problems" className="space-y-0.5 text-destructive-foreground">
              {problems.map((e, i) => (
                <li key={i}>
                  {e.node ? (
                    <>
                      <span className="font-medium">{name(e.node)}</span>: {e.msg}
                    </>
                  ) : (
                    e.msg
                  )}
                </li>
              ))}
            </ul>
          </AlertDescription>
        </Alert>
      )}
      {result && (
        <Alert variant={result.warnings.length ? 'warning' : 'success'}>
          <CircleCheck />
          <AlertDescription>
            <ul aria-label="Result" className="space-y-0.5">
              <li className="font-medium text-foreground">{result.ok}</li>
              {result.warnings.map((w, i) => <li key={i}>Warning: {w}</li>)}
            </ul>
          </AlertDescription>
        </Alert>
      )}
      {/* The latest deploy is the Loop tab's only when it carries the loop, or is still running (the Firmware tab shows the rest). */}
      {last && (last.loop || deployRunning.has(last.stage)) && <DeployProgress deploy={last} />}
      {loop && <ParamsPanel deviceId={id} loop={loop} canEdit={canEdit} />}
      {/* Keyed by source_id: a graph saved from here or elsewhere remounts the editor on the stored graph. */}
      <LoopEditor
        key={imported ? `import${imported.n}` : (loop?.source_id ?? 'none')}
        deviceId={id}
        boardId={device.board}
        graph={shown}
        canEdit={canEdit}
        busy={busy}
        onChange={setDraft}
        errors={errors}
        values={imported ? undefined : values} // live values are keyed by the saved loop's node ids
      />
    </div>
  )
}
