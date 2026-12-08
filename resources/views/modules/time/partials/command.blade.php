{{-- A command or file content to copy: $text (several lines possible), $caption (optional) --}}
<div class="mt-2">
    @if ($caption ?? null)<div class="text-xs text-gray-500 dark:text-gray-400">{{ $caption }}</div>@endif
    <div class="mt-1 flex items-start gap-2 rounded-lg bg-gray-900 px-3 py-2">
        <pre class="min-w-0 flex-1 overflow-x-auto font-mono text-xs leading-relaxed whitespace-pre text-gray-100" data-command>{{ $text }}</pre>
        <x-copy :value="$text" :show="false" class="mt-0.5" />
    </div>
</div>
