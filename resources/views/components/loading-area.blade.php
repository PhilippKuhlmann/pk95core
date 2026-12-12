{{--
    A data area that dims while a user action reloads it, with a small spinner at its top right
    (.loading-area in app.css; Livewire sets aria-busy after 150 ms, nothing moves).
      <x-loading-area target="setRange, host, hideBots"> … </x-loading-area>
    target: the Livewire actions and properties of the page's switchers, filters and search,
    never a poll. It is required: an area without a target would dim on every poll.
    slow: a hint shown next to the spinner when the loading takes longer than about 3 s
    (e.g. "Lange Zeiträume brauchen etwas …"), so it does not look stuck.
    :spinner="false": only dim, for areas whose control spins itself (a button with a turning
    icon) and where a corner spinner would sit on top of the content (a row of tiles).
--}}
@props(['target', 'slow' => null, 'spinner' => true])

@php
    $target = trim(is_array($target) ? implode(', ', $target) : (string) $target);
    if ($target === '') {
        throw new InvalidArgumentException('x-loading-area needs a target (the actions and properties of the user\'s controls).');
    }
@endphp

<div {{ $attributes->class(['loading-area', 'loading-quiet' => ! $spinner]) }} wire:loading.delay.short.attr="aria-busy" wire:target="{{ $target }}" data-loading-area>
    @if ($slow)
        <p class="loading-slow" role="status" data-loading-slow>{{ $slow }}</p>
    @endif
    {{ $slot }}
</div>
