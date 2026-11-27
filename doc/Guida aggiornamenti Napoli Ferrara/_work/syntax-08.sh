mt_dc -f "$MT_CHANGE/compose.rollback.yml" up -d \
  --no-build --pull never --force-recreate marcatempo nginx || exit 1
