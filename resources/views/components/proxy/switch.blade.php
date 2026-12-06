@props(['on' => false, 'label'])

{{-- On/off switch of the PK95 Proxy lists (wire:click on the element toggles on the server). --}}
<button type="button" role="switch" aria-checked="{{ $on ? 'true' : 'false' }}" aria-label="{{ $label }}" wire:loading.attr="disabled"
    {{ $attributes->class(['relative inline-flex h-6 w-11 shrink-0 items-center rounded-md p-[3px] transition-colors focus:outline-hidden focus:ring-2 focus:ring-cerulean-500 focus:ring-offset-2 dark:focus:ring-offset-gray-800',
        'bg-cerulean-600' => $on, 'bg-gray-300 dark:bg-gray-600' => ! $on]) }}>
    <span @class(['inline-block size-4.5 rounded-sm bg-white transition-transform',
        'translate-x-5' => $on, 'translate-x-0' => ! $on])></span>
</button>
