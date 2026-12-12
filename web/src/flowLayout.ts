// Where each node and band of "Where it went" goes: a port of the iOS app's FlowLayout (S17 Part B / D35). A pure
// function from the flow and a size to rectangles and band edges. Amounts become lengths here and never the other way
// round (sen → pixels only).
//
// Columns: sources on the left, sinks on the right, and between them the accounts in LAYERS: an account no other
// account pays is layer 0; one that others pay sits one layer right of the last that pays it (longest path), so banks
// come first, then the cards and wallets they pay. A link between accounts that would run backwards (two accounts
// paying each other) is an ARC around the right edge, drawn as its own band and never netted against its opposite.
//
// Lengths: one scale for the whole picture, the largest at which every column fits; a node too small to see is drawn
// at a minimum height (a tiny amount is never hidden). A node's bands share its height in proportion to their amounts.

export interface FlowNode {
  id: string;
  column: 0 | 1 | 2;
  kind: "income" | "account" | "spending" | "balancing" | "residual" | "attention";
  name: string;
  amount: number;
  members?: { key: string; name: string; amount: number }[];
  moved_within?: number;
  account?: string;
  account_type?: string;
  pending?: number; // of amount, the share from Maybank2u not on a statement yet
}

// A band is the statements' money or, when pending, money from Maybank2u not on a statement yet; never both. Two
// bands between the same nodes sit side by side, the confirmed one first.
export interface FlowLink {
  from: string;
  to: string;
  amount: number;
  pending?: boolean;
}

export interface Box {
  id: string;
  node: FlowNode;
  slot: number;
  x: number;
  y: number;
  w: number;
  h: number;
  label?: { x: number; y: number; anchor: "start" | "end"; full: boolean };
}

export interface Band {
  from: string;
  to: string;
  amount: number;
  pending: boolean;
  tone: FlowNode["kind"];
  arc: boolean;
  x0: number;
  y0: number;
  h0: number;
  x1: number;
  y1: number;
  h1: number;
  cx: number;
}

export interface Layout {
  boxes: Box[];
  bands: Band[];
}

const opt = { bar: 8, minNode: 2, minGap: 6, maxGap: 22, labelH: 15, arcBulge: 26 };

export function preferredHeight(nodes: FlowNode[]): number {
  const busiest = Math.max(0, ...[0, 1, 2].map((c) => nodes.filter((n) => n.column === c).length));
  return Math.min(620, Math.max(320, busiest * 30 + 80));
}

export function layout(
  nodes: FlowNode[],
  allLinks: FlowLink[],
  width: number,
  height: number,
  measure?: (text: string) => number,
  labelText?: (n: FlowNode) => { name: string; amount: string },
): Layout {
  const live = new Set(nodes.filter((n) => n.column !== 1 || n.amount > 0).map((n) => n.id));
  const links = allLinks.filter((l) => l.amount > 0 && live.has(l.from) && live.has(l.to));
  const touched = new Set(links.flatMap((l) => [l.from, l.to]));
  const drawn = nodes.filter((n) => touched.has(n.id));
  if (!links.length || width <= 0 || height <= 0) return { boxes: [], bands: [] };
  const byId = new Map(drawn.map((n) => [n.id, n]));
  const accountIds = drawn.filter((n) => n.column === 1).map((n) => n.id);
  const isAccount = new Set(accountIds);

  // Layers: depth-first from the accounts nobody pays; an edge into an account still being visited is an arc.
  const outE = new Map<string, number[]>();
  const inE = new Map<string, number[]>();
  links.forEach((l, i) => {
    if (isAccount.has(l.from) && isAccount.has(l.to)) {
      outE.set(l.from, [...(outE.get(l.from) ?? []), i]);
      inE.set(l.to, [...(inE.get(l.to) ?? []), i]);
    }
  });
  const state = new Map<string, number>();
  const arcs = new Set<number>();
  const visit = (id: string) => {
    state.set(id, 1);
    for (const i of outE.get(id) ?? []) {
      const t = links[i].to;
      const s = state.get(t) ?? 0;
      if (s === 1) arcs.add(i);
      else if (s === 0) visit(t);
    }
    state.set(id, 2);
  };
  for (const id of [...accountIds.filter((a) => !inE.has(a)), ...accountIds]) if (!state.has(id)) visit(id);
  const layerOf = new Map<string, number>();
  const layer = (id: string): number => {
    const known = layerOf.get(id);
    if (known !== undefined) return known;
    let d = 0;
    for (const i of inE.get(id) ?? []) if (!arcs.has(i)) d = Math.max(d, layer(links[i].from) + 1);
    layerOf.set(id, d);
    return d;
  };
  accountIds.forEach(layer);
  const layerCount = accountIds.length ? Math.max(...layerOf.values()) + 1 : 0;
  const slots = layerCount + 2;
  const slotOf = (n: FlowNode) => (n.column === 0 ? 0 : n.column === 2 ? slots - 1 : 1 + (layerOf.get(n.id) ?? 0));
  const columns: string[][] = Array.from({ length: slots }, () => []);
  for (const n of drawn) columns[slotOf(n)].push(n.id);

  // One scale: the largest at which every column fits.
  const amt = new Map(drawn.map((n) => [n.id, n.amount]));
  const needed = (ids: string[], k: number) =>
    ids.reduce((s, id) => s + Math.max((amt.get(id) ?? 0) * k, opt.minNode), 0) + Math.max(0, ids.length - 1) * opt.minGap;
  const smallest = Math.min(...columns.filter((c) => c.length).map((c) => c.reduce((s, id) => s + (amt.get(id) ?? 0), 0)));
  let lo = 0;
  let hi = height / Math.max(smallest, 1);
  for (let i = 0; i < 60; i++) {
    const mid = (lo + hi) / 2;
    if (columns.every((c) => needed(c, mid) <= height)) lo = mid;
    else hi = mid;
  }
  const hOf = (id: string) => Math.max((amt.get(id) ?? 0) * lo, opt.minNode);

  // Positions: evenly spaced bars; each column centred; accounts ordered by where their money comes from.
  const pitch = (width - opt.bar) / (slots - 1);
  const boxes = new Map<string, Box>();
  const stack = (ids: string[], slot: number) => {
    const total = ids.reduce((s, id) => s + hOf(id), 0);
    const gap = ids.length > 1 ? Math.min(opt.maxGap, Math.max(opt.minGap, (height - total) / (ids.length - 1))) : 0;
    let y = Math.max(0, (height - (total + gap * Math.max(0, ids.length - 1))) / 2);
    for (const id of ids) {
      boxes.set(id, { id, node: byId.get(id)!, slot, x: slot * pitch, y, w: opt.bar, h: hOf(id) });
      y += hOf(id) + gap;
    }
  };
  for (let s = 0; s < slots; s++) {
    let ids = columns[s];
    if (s > 0 && s < slots - 1) {
      const centre = (id: string) => {
        let w = 0;
        let sum = 0;
        links.forEach((l, i) => {
          const b = boxes.get(l.from);
          if (l.to === id && !arcs.has(i) && b) {
            w += l.amount;
            sum += l.amount * (b.y + b.h / 2);
          }
        });
        return w > 0 ? sum / w : null;
      };
      const order = new Map(ids.map((id, i) => [id, i]));
      ids = [...ids].sort((a, b) => {
        const ca = centre(a);
        const cb = centre(b);
        if (ca !== null && cb !== null && ca !== cb) return ca - cb;
        return order.get(a)! - order.get(b)!;
      });
    }
    stack(ids, s);
  }

  // Each node's bands share its height in proportion, ordered by where the other end is.
  const outSlot = new Map<number, [number, number]>();
  const inSlot = new Map<number, [number, number]>();
  const mid = (id: string) => {
    const b = boxes.get(id);
    return b ? b.y + b.h / 2 : 0;
  };
  for (const [id, box] of boxes) {
    const share = (idx: number[], other: (i: number) => string, into: Map<number, [number, number]>) => {
      const total = idx.reduce((s, i) => s + links[i].amount, 0);
      let y = box.y;
      for (const i of [...idx].sort((a, b) => mid(other(a)) - mid(other(b)) || a - b)) {
        const h = total > 0 ? (box.h * links[i].amount) / total : 0;
        into.set(i, [y, h]);
        y += h;
      }
    };
    share(links.map((_, i) => i).filter((i) => links[i].from === id), (i) => links[i].to, outSlot);
    share(links.map((_, i) => i).filter((i) => links[i].to === id), (i) => links[i].from, inSlot);
  }
  const bulge = Math.min(opt.arcBulge, pitch * 0.4);
  const bands: Band[] = [];
  links.forEach((l, i) => {
    const f = boxes.get(l.from);
    const t = boxes.get(l.to);
    const o = outSlot.get(i);
    const n = inSlot.get(i);
    if (!f || !t || !o || !n) return;
    const arc = arcs.has(i);
    const tone = f.node.column === 0 ? f.node.kind : t.node.column === 2 ? t.node.kind : "account";
    const x0 = f.x + f.w;
    const x1 = arc ? t.x + t.w : t.x;
    bands.push({ from: l.from, to: l.to, amount: l.amount, pending: !!l.pending, tone, arc, x0, y0: o[0], h0: o[1], x1, y1: n[0], h1: n[1], cx: arc ? Math.max(x0, x1) + bulge : 0 });
  });

  // Labels: accounts, then sinks, then sources; each takes the first free height along its bar; none overlaps.
  if (measure && labelText) {
    const room = pitch - opt.bar - 10;
    const taken: { x0: number; x1: number; y: number }[] = [];
    for (const col of [1, 2, 0]) {
      for (const n of drawn.filter((d) => d.column === col)) {
        const box = boxes.get(n.id)!;
        if (box.h < opt.labelH) continue;
        const t = labelText(n);
        const fullW = measure(t.name + "  " + t.amount) + 8;
        const nameW = measure(t.name) + 8;
        const full = fullW <= room;
        if (!full && nameW > room) continue;
        const w = full ? fullW : nameW;
        const end = col !== 0;
        const left = end ? box.x - 5 - w : box.x + box.w + 5;
        const lowest = box.y + opt.labelH / 2;
        const highest = box.y + box.h - opt.labelH / 2;
        const cands = [box.y + box.h / 2];
        for (let step = 1; step < 40; step++) {
          cands.push(box.y + box.h / 2 - step * (opt.labelH + 2), box.y + box.h / 2 + step * (opt.labelH + 2));
        }
        for (const y of cands) {
          if (y < lowest || y > highest) continue;
          if (taken.some((k) => Math.abs(k.y - y) < opt.labelH + 1 && left < k.x1 && k.x0 < left + w)) continue;
          taken.push({ x0: left, x1: left + w, y });
          box.label = { x: end ? box.x - 5 : box.x + box.w + 5, y, anchor: end ? "end" : "start", full };
          break;
        }
      }
    }
  }
  return { boxes: drawn.map((n) => boxes.get(n.id)!).filter(Boolean), bands };
}

/// A band as a closed path: top and bottom edges are curves, so it tapers between the two thicknesses. An arc leaves
/// the right edge of one account, reaches out to `cx` and comes back to the right edge of the other.
export function bandPath(b: Band): string {
  if (!b.arc) {
    const m = (b.x0 + b.x1) / 2;
    return `M${b.x0},${b.y0} C${m},${b.y0} ${m},${b.y1} ${b.x1},${b.y1} L${b.x1},${b.y1 + b.h1} C${m},${b.y1 + b.h1} ${m},${b.y0 + b.h0} ${b.x0},${b.y0 + b.h0} Z`;
  }
  const c = b.cx;
  const inner = c - Math.max(4, (b.h0 + b.h1) / 2);
  if (b.y1 >= b.y0) {
    return `M${b.x0},${b.y0} C${c},${b.y0} ${c},${b.y1 + b.h1} ${b.x1},${b.y1 + b.h1} L${b.x1},${b.y1} C${inner},${b.y1} ${inner},${b.y0 + b.h0} ${b.x0},${b.y0 + b.h0} Z`;
  }
  return `M${b.x0},${b.y0 + b.h0} C${c},${b.y0 + b.h0} ${c},${b.y1} ${b.x1},${b.y1} L${b.x1},${b.y1 + b.h1} C${inner},${b.y1 + b.h1} ${inner},${b.y0} ${b.x0},${b.y0} Z`;
}
