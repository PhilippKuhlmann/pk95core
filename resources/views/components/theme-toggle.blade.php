{{--
    Switch between light and dark appearance. resources/js/app.js drives the three IDs,
    so this belongs exactly once on a page. A top bar button (.bar-btn) with the Heroicons
    outline moon (shown in light mode) and sun (shown in dark mode), like PK95 Backup.
    Callers may add colours.
--}}
<button id="theme-toggle" type="button"
    data-tip="Zwischen hellem und dunklem Erscheinungsbild wechseln"
    aria-label="Zwischen hellem und dunklem Erscheinungsbild wechseln"
    {{ $attributes->merge(['class' => 'bar-btn']) }}>
    <x-icon name="moon" id="theme-toggle-dark-icon" class="hidden" />
    <x-icon name="sun" id="theme-toggle-light-icon" class="hidden" />
</button>
