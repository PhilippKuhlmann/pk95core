{{-- State of one entry: badge, block reason, last error, next attempt (entries table, twice: own column from sm, under the name below). --}}
@php use App\Modules\Dyndns\Entries; @endphp
<span class="{{ $badge }} {{ $stateTone }}" data-state="{{ $entryState }}">{{ $stateLabel }}</span>
@if ($entryState === 'blocked' && $reason !== '')
    <span class="mt-1 block text-xs text-rose-700 dark:text-rose-300" data-block-reason="{{ $reason }}">{{ Entries::BLOCK_REASONS[$reason] ?? $reason }}</span>
@endif
@if (in_array($entryState, ['retrying', 'blocked'], true) && ($e['last_error'] ?? '') !== '')
    <span class="mt-1 block text-xs text-gray-600 dark:text-gray-300">{{ $e['last_error'] }}</span>
@endif
@if ($entryState === 'retrying' && ($e['next_attempt_at'] ?? 0))
    <span class="mt-1 block text-xs text-gray-500 dark:text-gray-400">Nächster Versuch {{ Entries::ago($e['next_attempt_at']) }}</span>
@endif
