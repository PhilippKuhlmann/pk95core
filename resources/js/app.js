import { watchIdle } from './idle';
import { registerPasskeys } from './passkeys';
import { registerProxyMap } from './proxy-map';
import { connectDesign, registerParts } from './parts';

/*
 * PK95 Core UI behaviour. Alpine comes with the standard Livewire bundle, so everything
 * here is registered on 'alpine:init' (this module runs before Livewire starts Alpine).
 */

watchIdle();

connectDesign();

// While Core restarts (self update) the poll requests fail with 502 from a reverse proxy:
// no error dialog for those, the page reloads itself once Core is back.
document.addEventListener('livewire:init', () => {
    window.Livewire.interceptRequest(({ onError }) => {
        onError(({ preventDefault }) => {
            if (window.pk95Restarting) preventDefault();
        });
    });
});

// ---- loading skeletons (internal/ui/skeleton.templ) -----------------------------
// When a deferred page or tile replaces its skeleton, the real content fades in briefly
// (150 ms) instead of switching hard. Not with reduced motion.
document.addEventListener('livewire:init', () => {
    const calm = window.matchMedia('(prefers-reduced-motion: reduce)');
    window.Livewire.hook('morph', ({ el, toEl }) => {
        if (el.hasAttribute('data-skeleton') && !toEl.hasAttribute('data-skeleton')) el.__fromSkeleton = true;
    });
    window.Livewire.hook('morphed', ({ el }) => {
        if (!el.__fromSkeleton) return;
        delete el.__fromSkeleton;
        if (!calm.matches) el.animate([{ opacity: 0 }, { opacity: 1 }], { duration: 150, easing: 'ease-out' });
    });
});

document.addEventListener('alpine:init', () => {
    const Alpine = window.Alpine;
    registerParts(Alpine);
    registerPasskeys(Alpine);
    registerProxyMap(Alpine);

    // ---- Core restarting after a self update ---------------------------------------------
    // Waits until /up has been unreachable once and answers again, then reloads the page. The
    // card carries data-running while the server knows of a running update; when it vanishes
    // before Core ever went down (it was current), waiting ends without a reload.
    Alpine.data('coreRestart', (running) => ({
        waiting: false,
        details: false, // the folded-out details of the Core card
        init() {
            if (running) this.start();
        },
        start() {
            if (this.waiting) return;
            this.waiting = true;
            this.wait();
        },
        async wait() {
            window.pk95Restarting = true;
            let down = false;
            const until = Date.now() + 10 * 60 * 1000;
            while (Date.now() < until) {
                await new Promise((resolve) => setTimeout(resolve, 3000));
                if (!down && this.$root.dataset.running === undefined) {
                    window.pk95Restarting = false;
                    this.waiting = false;
                    return;
                }
                try {
                    const response = await fetch('/up', { cache: 'no-store' });
                    if (!response.ok) down = true;
                    else if (down) break;
                } catch (e) {
                    down = true;
                }
            }
            window.location.reload();
        },
    }));

    // ---- live deployment log console --------------------------------------------------------
    Alpine.data('deploymentLog', (initial) => ({
        lines: initial || [],
        autoscroll: true,
        init() {
            this.$nextTick(() => this.scrollDown());
        },
        append(lines) {
            if (!Array.isArray(lines) || !lines.length) return;
            const lastId = this.lines.length ? this.lines[this.lines.length - 1].id : 0;
            for (const l of lines) if (l.id > lastId) this.lines.push(l);
            if (this.lines.length > 5000) this.lines.splice(0, this.lines.length - 5000);
            if (this.autoscroll) this.$nextTick(() => this.scrollDown());
        },
        scrollDown() {
            const c = this.$refs.console;
            if (c) c.scrollTop = c.scrollHeight;
        },
        onScroll() {
            const c = this.$refs.console;
            this.autoscroll = c.scrollHeight - c.scrollTop - c.clientHeight < 40;
        },
        lineClass(l) {
            return {
                step: 'text-blue-text font-semibold pt-2',
                error: 'text-red-text font-semibold',
                success: 'text-green-text font-semibold',
                task: 'text-faint',
                out: 'text-console-ink',
            }[l.level] || 'text-faint';
        },
    }));
});
