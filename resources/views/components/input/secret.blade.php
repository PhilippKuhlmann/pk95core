{{--
    A write-only field (password, token, key of an app): the app never hands the value out, only
    whether one is stored. The input is not bound to Livewire (data-secret="<name>", wire:ignore),
    so a typed value never enters the component state that goes back to the browser; the form
    sends it as an argument of its save call (x-modal :secrets="true", or secretFields in app.js).
      <x-input.secret name="token" id="acc-token" feld="form.secrets.token" :set="true" :open="false"
          change="changeSecret('token')" remove="clearSecret('token')" restore="keepSecret('token')" />
    set: a value is stored („gesetzt“ with „Ändern“); open: the input is shown; cleared: it will
    be removed on save; remove: only for optional secrets (null = required, cannot be removed).
    multiline: a textarea (URL templates), otherwise a password input with an eye.
--}}
@props([
    'name',
    'id',
    'feld' => null,
    'set' => false,
    'open' => false,
    'cleared' => false,
    'change' => null,
    'remove' => null,
    'restore' => null,
    'multiline' => false,
    'placeholder' => null,
])

@php
    $showInput = ! $cleared && (! $set || $open);
    $link = 'text-sm font-medium text-cerulean-700 hover:underline dark:text-cerulean-300';
    $error = $feld && $errors->has($feld);
    $field = 'w-full rounded-lg shadow-xs dark:bg-gray-700 dark:text-gray-100 '.($error
        ? 'border-red-500 dark:border-red-500 focus:border-red-500 focus:ring-red-500'
        : 'border-gray-300 dark:border-gray-700 focus:border-cerulean-500 focus:ring-cerulean-500');
@endphp

<div {{ $attributes->merge(['class' => 'mt-1']) }} data-secret-field="{{ $name }}" data-secret-state="{{ $cleared ? 'cleared' : ($showInput ? 'input' : 'set') }}">
    @if ($cleared)
        <div class="flex min-h-[42px] flex-wrap items-center gap-x-3 gap-y-1">
            <span class="text-sm text-amber-800 dark:text-amber-300">Wird beim Speichern entfernt.</span>
            @if ($restore)<button type="button" wire:click="{{ $restore }}" class="{{ $link }}">Rückgängig</button>@endif
        </div>
    @elseif (! $showInput)
        <div class="flex min-h-[42px] flex-wrap items-center gap-x-3 gap-y-1">
            <span class="inline-flex items-center gap-1 rounded bg-green-100 px-1.5 py-0.5 text-xs font-medium text-green-800 dark:bg-green-900/60 dark:text-green-100">
                <x-icon name="check" class="h-3 w-3" sw="2.5" />gesetzt
            </span>
            @if ($change)<button type="button" wire:click="{{ $change }}" class="{{ $link }}" data-secret-change>Ändern</button>@endif
            @if ($remove)<button type="button" wire:click="{{ $remove }}" class="text-sm font-medium text-red-700 hover:underline dark:text-red-400">Entfernen</button>@endif
        </div>
    @else
        {{-- wire:ignore: a re-render (an error, another field) leaves the typed value alone --}}
        <div wire:ignore wire:key="secret-{{ $id }}" @if (! $multiline) class="relative" x-data="{ show: false }" @endif>
            @if ($multiline)
                <textarea id="{{ $id }}" data-secret="{{ $name }}" rows="3" spellcheck="false" autocomplete="off" @if ($placeholder) placeholder="{{ $placeholder }}" @endif
                    @if ($error) aria-invalid="true" @endif class="{{ $field }} font-mono text-xs"></textarea>
            @else
                <input id="{{ $id }}" type="password" x-bind:type="show ? 'text' : 'password'" data-secret="{{ $name }}" autocomplete="new-password"
                    spellcheck="false" @if ($placeholder) placeholder="{{ $placeholder }}" @endif @if ($error) aria-invalid="true" @endif class="{{ $field }} pr-10">
                <button type="button" x-on:click="show = !show" tabindex="-1" x-bind:aria-label="show ? 'Eingabe verbergen' : 'Eingabe anzeigen'"
                    class="absolute inset-y-0 right-0 flex items-center px-3 text-gray-400 hover:text-cerulean-600 focus:outline-hidden dark:text-gray-500 dark:hover:text-gray-300">
                    <x-icon name="eye" class="h-5 w-5" sw="1.7" x-show="!show" />
                    <x-icon name="eye-off" class="h-5 w-5" sw="1.7" x-show="show" x-cloak />
                </button>
            @endif
        </div>
        @if ($set && $restore)
            <button type="button" wire:click="{{ $restore }}" class="mt-1 {{ $link }}">Gespeicherten Wert behalten</button>
        @endif
    @endif
</div>
