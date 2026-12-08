{{--
    PK95 Time: the warnings of /api/status ({level, code, message}), each with a link to the page
    that deals with it (TimePage::WARNING_PAGES). $warnings, $installedApp; $only: codes to show
    (null = all).
--}}
@php
    use App\Modules\Time\Overview;
    $shown = array_values(array_filter($warnings, fn ($w) => ($only ?? null) === null || in_array($w['code'] ?? '', $only, true)));
    $here = $here ?? null;
@endphp
@if ($shown)
    <x-panel class="m-3" polster="eng" data-warnings>
        <ul class="space-y-2">
            @foreach ($shown as $w)
                @php $critical = ($w['level'] ?? '') === 'critical'; $page = Overview::WARNING_PAGES[$w['code'] ?? ''] ?? null; @endphp
                <li class="flex flex-wrap items-start gap-x-2 gap-y-1 text-sm" data-warning="{{ $w['code'] ?? '' }}">
                    <x-icon name="warn" @class(['mt-0.5 h-4 w-4 shrink-0', 'text-rose-600 dark:text-rose-400' => $critical, 'text-amber-600 dark:text-amber-400' => ! $critical]) sw="2" />
                    <span class="min-w-0 flex-1 basis-56 text-gray-800 dark:text-gray-200">{{ $w['message'] ?? $w['code'] ?? '' }}</span>
                    @if ($page && $page !== $here)
                        <a href="{{ route('apps.page', [$installedApp, $page]) }}" wire:navigate class="ml-6 shrink-0 text-sm font-medium text-cerulean-700 hover:underline sm:ml-0 dark:text-cerulean-300">{{ Overview::PAGE_LINKS[$page] }}</a>
                    @endif
                </li>
            @endforeach
        </ul>
    </x-panel>
@endif
