{{-- PK95 Time: the answer of POST /api/sources/test. $tested, $closable --}}
@php use App\Modules\Time\Sources; @endphp
<div @class(['rounded-lg px-3 py-2 text-sm', 'bg-green-50 text-green-900 dark:bg-green-900/30 dark:text-green-100' => $tested['ok'] ?? false,
    'bg-amber-50 text-amber-900 dark:bg-amber-900/30 dark:text-amber-100' => ! ($tested['ok'] ?? false)]) data-test-result="{{ ($tested['ok'] ?? false) ? 'ok' : 'failed' }}">
    <div class="flex items-start justify-between gap-2">
        <div class="min-w-0">
            @if ($tested['ok'] ?? false)
                <span class="font-medium">{{ $tested['host'] }} antwortet</span>
                @if (($tested['address'] ?? '') !== '' && $tested['address'] !== $tested['host'])<span class="font-mono">({{ $tested['address'] }})</span>@endif:
                Stratum {{ (int) ($tested['stratum'] ?? 0) }}, Abweichung {{ Sources::signedMs($tested['offset_ms'] ?? null) }}, Laufzeit {{ Sources::ms((float) ($tested['delay_ms'] ?? 0)) }}{{ ($tested['nts'] ?? false) ? ', mit NTS' : '' }}.
            @else
                <span class="font-medium">{{ $tested['host'] }}:</span>
            @endif
            {{ $tested['message'] ?? '' }}
        </div>
        @if ($closable ?? false)
            <x-input.symbolknopf titel="Schließen" ton="grau" wire:click="closeTest"><x-icon name="x" class="h-4 w-4" /></x-input.symbolknopf>
        @endif
    </div>
</div>
