{{--
    Segment switcher (range, metric, kind …): one button per option, the active one blue.
      <x-segments :options="Overview::RANGES" :active="$range" action="setRange" label="Zeitraum" />
      <x-segments :options="[0 => 'Nur Seiten', 1 => 'Alle']" :active="$all" model="all" label="…" />
    action: Livewire method called with the key; model: property set to the key ($set). With a
    bool active, the keys 0 and 1 stand for false and true.
    variant: joined (one bar) | chips (single buttons, wrap); size: sm | xs; button: extra
    classes of every button.
    While it loads, the clicked option looks chosen at once and shows a spinner after 150 ms
    (data-segments in app.css); wire:target is the action or the property, so a poll never does.
--}}
@props([
    'options' => [],
    'active' => null,
    'action' => null,
    'model' => null,
    'label',
    'variant' => 'joined',
    'size' => 'sm',
    'button' => '',
])

@php
    if (($action === null) === ($model === null)) {
        throw new InvalidArgumentException('x-segments needs either an action or a model.');
    }
    $chips = $variant === 'chips';
    $wrap = $chips ? 'flex flex-wrap gap-1' : 'flex rounded-lg border border-gray-200 bg-white p-0.5 dark:border-gray-700 dark:bg-gray-800';
    $sizes = $chips
        ? ['sm' => 'px-3 py-1.5 text-sm', 'xs' => 'px-2.5 py-1 text-xs']
        : ['sm' => 'px-3 py-1 text-sm', 'xs' => 'px-2.5 py-1 text-xs max-sm:min-h-9'];
    $on = $chips ? 'border-cerulean-600 bg-cerulean-600 text-white' : 'bg-cerulean-600 text-white';
    $off = $chips
        ? 'border-gray-200 bg-white text-gray-700 hover:bg-gray-100 dark:border-gray-700 dark:bg-gray-800 dark:text-gray-300 dark:hover:bg-gray-700'
        : 'text-gray-700 hover:bg-gray-100 dark:text-gray-300 dark:hover:bg-gray-700';
    $base = ($chips ? 'rounded-lg border transition-colors ' : 'rounded-md ').($sizes[$size] ?? $sizes['sm']).' '.$button;
    $bool = is_bool($active);
    $value = fn ($key) => \Illuminate\Support\Js::from($bool ? (bool) $key : $key);
    $call = fn ($key) => $action !== null
        ? $action.'('.$value($key).')'
        : '$set('.\Illuminate\Support\Js::from($model).', '.$value($key).')';
@endphp

<div {{ $attributes->class($wrap) }} role="group" aria-label="{{ $label }}" data-segments="{{ $chips ? 'chips' : 'joined' }}"
    wire:loading.delay.short.attr="aria-busy" wire:target="{{ $action ?? $model }}">
    @foreach ($options as $key => $optionLabel)
        @php $isOn = $bool ? $active === (bool) $key : (string) $active === (string) $key; @endphp
        <button type="button" wire:click="{{ $call($key) }}" aria-pressed="{{ $isOn ? 'true' : 'false' }}"
            class="{{ $base }} {{ $isOn ? $on : $off }}">{{ $optionLabel }}</button>
    @endforeach
</div>
