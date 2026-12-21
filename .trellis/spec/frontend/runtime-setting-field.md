# Adding a Runtime Setting Field

> Every runtime setting is wired through several layers; missing one silently
> breaks labels, validation, or WS traffic rather than failing a build.

When adding a key to `state.RuntimeSettings` (for example
`affinity_prompt_prefix_bytes`):

1. **Backend**
   - `internal/state/runtime_settings.go`: key constant, add to
     `IsRuntimeSettingKey`, default value (and range constants), `ResolveRuntimeSettings`
     parse branch, `ValidateRuntimeSetting` branch. Group-level override is
     rejected unless explicitly added to the group-overridable list — tests in
     `runtime_settings_test.go` assert system-only keys are rejected per-group.
   - `internal/control/settings.go`: field on `SettingsValuesResponse` and
     `mapSettingsResponse`.
   - Any request path that consumes the setting must receive it from the
     snapshot, not a package constant. E.g. affinity prefix bytes flows through
     `dialect.ParsedRequest.AffinityPrefixBytes` set in `gateway/handler.go` and
     in the Responses WebSocket turn path (`gateway/websocket_turn.go` →
     `inspectWebsocketRequest(body, snapshot.Settings.AffinityPromptPrefixBytes)`).
2. **Classic frontend**
   - `web/src/frontends/classic/app/resources/settings.ts` (`runtimeSettingKeys`,
     `TimeoutSettingKey` exclusion list, `SettingsValues`/`SettingsPatch`,
     `projectSettings` bounds), `settings-patch.ts` (key group + validator),
     `RoutingSettingsSection.vue` (numeric key list, min/max, unit),
     `SettingsView.vue` (`invalidKeys` branch **and** the `settingLabel` /
     `sectionForKey` switch arms — missing them drops the label or routes focus
     to the wrong section), and all three locale files.
3. **Modern frontend**
   - `web/src/frontends/modern/api/settings.ts` `settingNumbers` (range + `unit`),
     `features/settings/SettingsView.vue` (`sectionFields` and the numeric group
     list), `i18n/locales/settings-form.ts` (label, description and the unit
     key such as `bytes`/`entries` in zh/en/ja — the unit label is looked up as
     `settingsForm.<unit>`).

Validation limits on both frontends must match the backend range exactly; tests
should cover default, update, reset and out-of-range values.
