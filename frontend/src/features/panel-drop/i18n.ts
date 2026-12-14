// Translations for dropping issues onto the issue panel. Keep de/en keys identical (type-checked in i18n.tsx).
export const panelDropI18n = {
  de: {
    'drop.subtask': '{key} ist jetzt Unterticket von {parent}',
    'drop.link.blocks': '{key} blockiert jetzt {other}',
    'drop.link.blocked_by': '{key} wird jetzt von {other} blockiert',
    'drop.link.duplicates': '{key} ist jetzt Duplikat von {other}',
    'drop.link.duplicated_by': '{other} ist jetzt Duplikat von {key}',
    'drop.link.relates': '{key} und {other} sind jetzt verknüpft',
    'drop.epic': '{key} ist jetzt in {epic}',
    'drop.epicOut': '{key} ist nicht mehr in {epic}',
  },
  en: {
    'drop.subtask': '{key} is now a subtask of {parent}',
    'drop.link.blocks': '{key} now blocks {other}',
    'drop.link.blocked_by': '{key} is now blocked by {other}',
    'drop.link.duplicates': '{key} is now a duplicate of {other}',
    'drop.link.duplicated_by': '{other} is now a duplicate of {key}',
    'drop.link.relates': '{key} and {other} are now linked',
    'drop.epic': '{key} is now in {epic}',
    'drop.epicOut': '{key} is no longer in {epic}',
  },
}
