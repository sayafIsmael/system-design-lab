/**
 * A tiny TCP proxy placed between the services and their dependencies, so that
 * outages and latency can be injected for real, without touching Docker.
 */
import { connect, createServer, type Socket } from 'node:net';
import type { FaultMode, FaultTarget } from '../lib/types.ts';

interface Link {
  listen: number;
  host: string;
  port: number;
  mode: FaultMode;
  latencyMs: number;
  sockets: Set<Socket>;
}

export class FaultProxy {
  links: Record<FaultTarget, Link>;

  constructor(targets: Record<FaultTarget, { listen: number; host: string; port: number }>) {
    const make = (t: { listen: number; host: string; port: number }): Link => ({
      ...t, mode: 'up', latencyMs: 0, sockets: new Set(),
    });
    this.links = { cache: make(targets.cache), database: make(targets.database) };
  }

  start() {
    for (const link of Object.values(this.links)) {
      createServer((client) => this.pipe(link, client)).listen(link.listen);
    }
  }

  set(target: FaultTarget, mode: FaultMode, latencyMs = 0) {
    const link = this.links[target];
    link.mode = mode;
    link.latencyMs = mode === 'slow' ? latencyMs : 0;
    if (mode === 'down') for (const socket of link.sockets) socket.destroy();
  }

  reset() {
    this.set('cache', 'up');
    this.set('database', 'up');
  }

  state() {
    const view = (l: Link) => ({ mode: l.mode, latencyMs: l.latencyMs });
    return { cache: view(this.links.cache), database: view(this.links.database) };
  }

  private pipe(link: Link, client: Socket) {
    if (link.mode === 'down') return void client.destroy();
    const upstream = connect(link.port, link.host);
    link.sockets.add(client).add(upstream);
    const close = () => {
      client.destroy();
      upstream.destroy();
      link.sockets.delete(client);
      link.sockets.delete(upstream);
    };
    client.on('error', close).on('close', close);
    upstream.on('error', close).on('close', close);
    client.pipe(upstream);

    // Delay replies while keeping their order, even if the latency changes mid-stream.
    let releaseAt = 0;
    upstream.on('data', (chunk) => {
      const now = Date.now();
      releaseAt = Math.max(releaseAt, now + link.latencyMs);
      const wait = releaseAt - now;
      const send = () => { if (!client.destroyed) client.write(chunk); };
      if (wait <= 0) send();
      else setTimeout(send, wait);
    });
  }
}
