{{--
    The plain (non-secret) fields of a provider, built from GET /api/providers:
      @include('modules.dyndns.partials.fields', ['fields' => …, 'model' => 'form.config', 'idp' => 'acc'])
    type string | url | int | bool | select | text | regex (monospace); label, help, placeholder, required, min, max, options.
    The app's 422 names them "config.username" / "options.zone" → error key "<model>.<key>".
--}}
@foreach ($fields as $f)
    @php
        $key = (string) $f['key'];
        $name = $model.'.'.$key;
        $id = $idp.'-'.$key;
        $type = (string) ($f['type'] ?? 'string');
        $help = (string) ($f['help'] ?? '');
        $placeholder = (string) ($f['placeholder'] ?? '');
    @endphp
    @if ($type === 'bool')
        <div class="md:col-span-2" wire:key="{{ $id }}">
            <x-input.checkbox wire:model="{{ $name }}" :label="$f['label'] ?? $key" :hilfe="$help ?: null" />
            <x-input.fehler :feld="$name" />
        </div>
    @else
        <x-field :label="$f['label'] ?? $key" :for="$id" :feld="$name" :hilfe="$help ?: null" :required="(bool) ($f['required'] ?? false)"
            :class="$type === 'text' ? 'md:col-span-2' : ''" wire:key="{{ $id }}">
            @if ($type === 'select')
                <x-input.select :id="$id" :feld="$name" wire:model="{{ $name }}" class="mt-1">
                    @foreach ((array) ($f['options'] ?? []) as $o)
                        <option value="{{ $o['value'] ?? '' }}">{{ $o['label'] ?? ($o['value'] ?? '') }}</option>
                    @endforeach
                </x-input.select>
            @elseif ($type === 'text')
                <x-input.textarea :id="$id" :feld="$name" wire:model="{{ $name }}" rows="3" :placeholder="$placeholder ?: null" class="mt-1" />
            @elseif ($type === 'int')
                <x-input.text :id="$id" :feld="$name" wire:model="{{ $name }}" type="number" inputmode="numeric"
                    :min="$f['min'] ?? null" :max="$f['max'] ?? null" class="mt-1 w-full" />
            @else
                <x-input.text :id="$id" :feld="$name" wire:model="{{ $name }}" :type="$type === 'url' ? 'url' : 'text'" :placeholder="$placeholder ?: null"
                    autocomplete="off" spellcheck="false" :class="$type === 'regex' ? 'mt-1 w-full font-mono' : 'mt-1 w-full'" data-field-type="{{ $type }}" />
            @endif
        </x-field>
    @endif
@endforeach
