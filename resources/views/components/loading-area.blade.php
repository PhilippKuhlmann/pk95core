{{--
    A data area that dims while a user action reloads it, with a small spinner at its top right
    (.loading-area in app.css; Livewire sets aria-busy after 150 ms, nothing moves).
      <x-loading-area target="setRange, host, hideBots"> … </x-loading-area>
    target: the Livewire actions and properties of the page's switchers, filters and search,
    never a poll. It is required: an area without a target would dim on every poll.
--}}
@props(['target'])

@php
    $target = trim(is_array($target) ? implode(', ', $target) : (string) $target);
    if ($target === '') {
        throw new InvalidArgumentException('x-loading-area needs a target (the actions and properties of the user\'s controls).');
    }
@endphp

<div {{ $attributes->class('loading-area') }} wire:loading.delay.short.attr="aria-busy" wire:target="{{ $target }}" data-loading-area>
    {{ $slot }}
</div>
