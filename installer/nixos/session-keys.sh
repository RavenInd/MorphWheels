#!/usr/bin/env bash
# Test bindings for this session only. Never edit Hyprland or Home Manager files.
set -euo pipefail
die(){ printf '%s\n' "$*" >&2; exit 1; }
[[ -n ${HYPRLAND_INSTANCE_SIGNATURE:-} ]] || die "Запусти команду в Hyprland."
command -v hyprctl >/dev/null || die "В сеансе не найден hyprctl."
ctl(){ timeout 4 hyprctl "$@"; }
shortcuts=$(ctl -j globalshortcuts) || die "Не удалось запросить GlobalShortcuts."
binds=$(ctl -j binds) || die "Не удалось прочитать клавиши Hyprland."
jq -e 'type=="array"' <<<"$binds" >/dev/null || die "Не удалось проверить конфликты."
mode=ini
if [[ $(ctl eval 'return' 2>/dev/null || true) == ok ]];then mode=lua;fi
case "${1:-}" in
  --check) apply=no;;
  --apply) apply=yes;;
  *) die "Укажи --check или --apply.";;
esac
missing=0
registered=0
pairs=(F10:team:76 F11:sound:95 F8:all:74 F7:reactions:73)
if jq -e 'any(.[]; (.description // "") | startswith("MorphWheels ring"))' <<<"$shortcuts" >/dev/null;then
 printf '%s\n' '! Для переназначенных колёс используй настройку горячих клавиш Hyprland.'
fi
for pair in "${pairs[@]}";do
  IFS=: read -r key action code <<<"$pair"
  # Disabled or remapped wheels have no corresponding default action.
  if ! jq -e --arg action "$action" 'any(.[]; .description == ("MorphWheels "+$action))' <<<"$shortcuts" >/dev/null;then
    continue
  fi
  registered=1
  if ! id=$(jq -er --arg action "$action" '
     [.[] | select(.description == ("MorphWheels "+$action))
      | .name | select(type=="string" and endswith(":"+$action))] | unique |
     if length==1 then .[0] else empty end' <<<"$shortcuts") ||
     [[ ! $id =~ ^[A-Za-z0-9._-]+:(team|sound|all|reactions)$ ]]; then
    printf '%s · команда %s не зарегистрирована. Открой MorphWheels и разреши GlobalShortcuts.\n' "$key" "$action"
    missing=1;continue
  fi
  if ! count=$(jq -er --arg k "$key" --argjson code "$code" '
       [.[]|select(((.key // "")|ascii_upcase)==$k or .keycode==$code or .key==("code:"+($code|tostring)))]|length' <<<"$binds"); then
    die "Не удалось проверить занятые клавиши."
  fi
  if ((count>0));then
    printf '%s · привязка уже есть. Не меняю. Цель MorphWheels — %s\n' "$key" "$id"
    continue
  fi
  if [[ $apply == no ]];then
    printf '%s · %s доступна, клавиша свободна.\n' "$key" "$id"
    continue
  fi
  if [[ $mode == lua ]];then
    result=$(ctl eval "hl.bind(\"$key\", hl.dsp.global(\"$id\"))") || result=error
  else
    result=$(ctl keyword bind ", $key, global, $id") || result=error
  fi
  if [[ $result != ok ]];then
    printf '%s · Hyprland отклонил назначение. Цель %s\n' "$key" "$id" >&2;missing=1
  else
    printf '%s → %s · до перезагрузки конфигурации Hyprland\n' "$key" "$id"
  fi
done
((registered)) || die "Нет стандартных сочетаний. Проверь активные колёса и разрешение GlobalShortcuts."
exit "$missing"
