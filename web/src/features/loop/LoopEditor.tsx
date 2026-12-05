import '@xyflow/react/dist/style.css'
import { Background, Controls, ReactFlow, useEdgesState, useNodesState } from '@xyflow/react'
import { useEffect, useMemo, useState } from 'react'
import { boardOf } from '@/api/boards'
import type { Graph } from '@/api/loop'
import { cn } from '@/lib/utils'
import { canConnect, fromGraph, newNode, portOf, toGraph, wireEdge, type OpData, type OpNode } from './graph'
import { Inspector } from './Inspector'
import { OpNodeView } from './OpNode'
import { Palette } from './Palette'

// Outside the component: a new nodeTypes object on each render makes React Flow remount every node.
const nodeTypes = { op: OpNodeView }
// The handle colours in OpNode: what each wire carries.
const legend = [['bg-info', 'on / off'], ['bg-warning', 'number'], ['bg-muted-foreground', 'either'], ['bg-violet-500', 'remote link']] as const

/**
 * LoopEditor is the canvas. It owns the nodes and wires, starting from graph (later changes to graph
 * are ignored: remount it with a key). onChange gets the graph after every change, including the first
 * render, and must be stable (a useState setter), or each call re-renders into another.
 */
export function LoopEditor({ deviceId, boardId, graph, canEdit, busy, onChange, errors, values }: {
  deviceId: string; boardId: string; graph: Graph; canEdit: boolean; onChange?: (g: Graph) => void
  /** busy locks the canvas while a save or deploy runs: its success remounts the editor, which would drop edits. */
  busy?: boolean
  /** Display only, graph id → text: an error outlines the node, a value shows under its name. */
  errors?: Record<string, string>; values?: Record<string, string>
}) {
  const [start] = useState(() => fromGraph(graph))
  const edit = canEdit && !busy
  const [nodes, setNodes, onNodesChange] = useNodesState<OpNode>(start.nodes)
  const [edges, setEdges, onEdgesChange] = useEdgesState(start.edges)
  useEffect(() => onChange?.(toGraph(nodes, edges)), [nodes, edges, onChange])
  // Decorated copies for React Flow only: the state nodes, toGraph and the inspector never see error or live.
  const shown = useMemo(
    () => nodes.map((n) => (errors?.[n.id] || values?.[n.id] !== undefined ? { ...n, data: { ...n.data, error: errors?.[n.id], live: values?.[n.id] } } : n)),
    [nodes, errors, values],
  )

  // A new node lands selected, in a grid beside the others, so the inspector opens on it.
  const add = (type: string) =>
    edit && setNodes((ns) => [
      ...ns.map((n) => ({ ...n, selected: false })),
      { ...newNode(type, ns, { x: 40 + (ns.length % 4) * 200, y: 40 + (Math.floor(ns.length / 4) % 6) * 110 }), selected: true },
    ])

  const selected = nodes.find((n) => n.selected)
  const update = (id: string, d: Partial<OpData>) =>
    setNodes((ns) => ns.map((n) => (n.id === id ? { ...n, data: { ...n.data, ...d } } : n)))
  const remove = (id: string) => {
    setNodes((ns) => ns.filter((n) => n.id !== id))
    setEdges((es) => es.filter((e) => e.source !== id && e.target !== id))
  }

  return (
    <div className={cn('grid gap-3', canEdit ? 'lg:grid-cols-[14rem_1fr_18rem]' : 'lg:grid-cols-[1fr_18rem]')}>
      {canEdit && <Palette onAdd={add} />}
      <div className="relative h-[65vh] min-h-80 overflow-hidden rounded-2xl border bg-card">
        <ReactFlow
          nodes={shown}
          edges={edges}
          nodeTypes={nodeTypes}
          onNodesChange={onNodesChange}
          onEdgesChange={onEdgesChange}
          onConnect={(c) => setEdges((es) => [...es, wireEdge({ from: c.source, to: c.target, port: portOf(c.targetHandle) })])}
          isValidConnection={(c) => canConnect(nodes, edges, c)}
          nodesDraggable={edit}
          nodesConnectable={edit}
          deleteKeyCode={edit ? ['Backspace', 'Delete'] : null}
          fitView
          fitViewOptions={{ maxZoom: 1 }}
        >
          <Background gap={16} />
          <Controls showInteractive={false} />
        </ReactFlow>
        {!nodes.length && (
          <p className="pointer-events-none absolute inset-0 flex items-center justify-center p-6 text-center text-muted-foreground text-sm">
            {canEdit ? 'Empty loop. Pick a node from the list, or start from Examples above.' : 'No loop on this device yet.'}
          </p>
        )}
        <p className="pointer-events-none absolute top-2 left-3 flex flex-wrap items-center gap-3 text-[11px] text-muted-foreground">
          {legend.map(([c, t]) => (
            <span key={t} className="inline-flex items-center gap-1">
              <span className={cn('size-2 rounded-full', c)} />
              {t}
            </span>
          ))}
        </p>
      </div>
      <Inspector
        node={selected}
        board={boardOf(boardId)}
        deviceId={deviceId}
        canEdit={edit}
        onChange={(d) => selected && update(selected.id, d)}
        onDelete={() => selected && remove(selected.id)}
      />
    </div>
  )
}
