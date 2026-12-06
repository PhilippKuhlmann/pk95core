{{--
    The logo of a PK95 app (App\Support\AppLogo): public/img/apps/<app_id>.svg inline, Core's
    own logo for 'core'. app: an InstalledApp, a catalog AppDefinition or an app id. size in px
    (below 28 the sign is drawn thicker). Without a logo file the app's icon stands in a tile
    of the same size, like before; icon names it for a plain id (default: from the app).
    Decorative: the name always stands next to it.
      <x-app-logo :app="$app" :size="20" />
--}}
@props(['app', 'size' => 20, 'icon' => null])

@php
    use App\Support\AppLogo;
    $size = (int) $size;
    $id = AppLogo::id($app);
    $svg = AppLogo::svg($id, $size);
@endphp

@if ($svg !== null)
    {!! preg_replace('/^<svg\b/', '<svg '.$attributes->merge(['class' => 'shrink-0'])->toHtml().' width="'.$size.'" height="'.$size.'" aria-hidden="true" focusable="false" data-app-logo="'.e($id).'"', $svg, 1) !!}
@else
    <span {{ $attributes->merge(['class' => 'inline-flex shrink-0 items-center justify-center rounded-md bg-cerulean-50 text-cerulean-600 dark:bg-gray-700 dark:text-cerulean-400']) }}
        style="width: {{ $size }}px; height: {{ $size }}px" aria-hidden="true" data-app-logo-fallback="{{ $id }}">
        <x-icon :name="$icon ?? AppLogo::fallbackIcon($app)" class="h-3/5 w-3/5" />
    </span>
@endif
