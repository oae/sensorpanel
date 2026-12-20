# Night Flight

Night Flight is an animated anime theme for the 1920x462 Trofeo panel in portrait
orientation (462x1920, `--orientation 90`). An original character keeps you company
at the top of the panel, reports what your homelab bot says, and shows how your AI
agents and coding models are doing. Everything below her is regular native-theme
widgets fed by sensors and by values you push.

<p align="center">
  <img src="screenshots/night-flight.png" alt="Night Flight, Aviator" height="640">
  &nbsp;
  <img src="screenshots/night-flight-wanderer.png" alt="Night Flight, Wanderer" height="640">
  &nbsp;
  <img src="screenshots/night-flight-idle.png" alt="Night Flight, sleep screen" height="640">
</p>

Aviator (left), Wanderer (middle) and the sleep screen (right), rendered with
`theme snapshot-native` and made-up values.

The theme reads data, it never fetches any. Everything that is not a local sensor
(the bot's line, token rates, usage limits, agents, events) comes from a feeder you
run yourself, through [external data](../README.md#external-data-alerts-events-custom-values).
Values that are not pushed leave their widgets empty, so you can feed only the
sections you want.

## Install

Night Flight is not bundled in the binary (its art is about 110 MB). Copy the theme
from a checkout into the themes directory, without the `source/` art sources, and
select it:

```bash
rsync -a --exclude source/ themes/night-flight/ "$(sensorpanel theme path)/night-flight/"
sensorpanel theme select night-flight
sensorpanel run --orientation 90 --renderer native
```

## The panel, top to bottom

| Section | What it shows | Data |
|---|---|---|
| Clock | time, date, office temperature | clock, `office_temp` |
| Character | a 24 fps loop with gestures (below) | `react`, `react_seq`, `talking` |
| Homelab Bot banner | a status pill, the bot's latest line in two rows, four status chips | `banner_*`, `chip_*` |
| AI USAGE | total tok/s, four usage rings, your top 5 models with a 60 s sparkline each | `tok_total`, `claude_*`, `codex_*`, `mN_*` |
| AGENTS | up to four agent threads: the running ones first with their status and subagent count, then the latest finished ones, dimmed | `agentN_*`, `agents_*` |
| CPU / GPU | load, temperature and a segment bar each | sensors |
| NET / RAM / PC DRAW | network, memory, wall power | sensors, `pc_power_w` |
| Next episode | the next show on your watch list | `next_episode_show`, `next_episode` |

After 20 s without keyboard or mouse input (Linux, needs read access to
`/dev/input`) the panel goes to its **sleep screen**: the same dashboard,
with the same live values, in moonlight grey. She falls asleep with her drone
under a moon: she breathes, Z's drift up and the moon's glow pulses, in a 6 s
loop at 6 fps. The episode strip says おやすみ instead. Nothing moves when the
panel falls asleep or wakes. The theme's `sleep` block sets this up (see
[Creating themes](creating-themes.md)). Without its rendered frames the older
sleep screen is used: AGENTS becomes **WHILE YOU WERE AWAY**, CPU/GPU becomes
**NEXT UP** and NET/RAM a compact CPU, GPU and PC DRAW row.

<p align="center">
  <img src="screenshots/night-flight-sleep.webp" alt="Night Flight sleep screen, animated: she breathes, Z's drift up, the moon glows" width="300">
</p>

## Characters

Two characters share the layout: **Aviator** (default, headphones, a round drone) and
**Wanderer** (visor, braid, an eye drone). Switch with

```bash
sensorpanel theme variant night-flight wanderer   # or aviator
```

A running dashboard switches at once. See [Variants](creating-themes.md#variants).

## Gestures and reactions

Both characters have the same 13 clips: `blink`, `glance`, `hair_touch`, `gear_touch`,
`companion`, `stretch`, `yawn`, `nod`, `wave`, `startled`, `cheer`, `vibe` and the
`talk` track.

- **On their own:** she blinks every 5-14 s, and every 8-25 s does one of `glance`,
  `hair_touch`, `gear_touch`, `companion` or `stretch`; `yawn` only between 22:00
  and 06:00.
- **Reactions:** push a clip id in `react` together with a new `react_seq` (any value
  that changes, a counter or a timestamp) and she plays it once.
- **Talking:** while `talking` is true, the `talk` track moves her mouth.
- **Waking:** coming back after 10 minutes of sleep, she waves.

```bash
echo '{"source":"me","values":{"react":"cheer","react_seq":"'"$(date +%s)"'"}}' | sensorpanel external push -
```

The [Clips](creating-themes.md#clips) section explains the triggers and the clip format.

## Homelab Bot banner

The banner is the character's voice: what your homelab or chat bot last reported,
summarised into one short line.

| Key | Type | Meaning |
|---|---|---|
| `banner_state` | string | `ok`, `working`, `needs_you` or `problem`: the pill's colour (cyan, amber, orange, red) and glyph |
| `banner_pill` | string | the pill's text, e.g. `ALL OK`, `WORKING`, `NEEDS YOU`, `2 PROBLEMS` |
| `banner_when` | string | when the line was written, e.g. `09:00` (up to 6 characters) |
| `banner_line1`, `banner_line2` | string | the line, already wrapped: about 28 characters per row |
| `chip_ha`, `chip_servarr`, `chip_backups`, `chip_saber` | string | `ok`, `busy`, `warn`, `off` or `zz` (asleep) |

The four chip labels (HA, SERVARR, BACKUPS, SABER) are drawn into the art. To rename
them, edit the art sources and render again (see [Art](#art)).

A good feeder fires a reaction when the state changes: `nod` for ok, `gear_touch`
for working, `wave` for needs you, `startled` for a problem.

<p align="center">
  <img src="screenshots/night-flight-bot-aviator.webp" alt="Aviator reacting to the banner states" width="300">
  &nbsp;
  <img src="screenshots/night-flight-bot-wanderer.webp" alt="Wanderer reacting to the banner states" width="300">
</p>

All OK with a nod, working with `gear_touch`, needs you with a wave, a problem with
`startled`, and a reaction line with the `talk` track.

## AI USAGE

**Rings.** Two Claude rings (weekly limit and the Fable weekly limit) fill with the %
left and carry a white tick where an even pace would be. Two Codex rings (5-hour
session and week) are split into one arc per account (1-4), each filled by that
account's % left, with the mean in the middle.

| Key | Type | Meaning |
|---|---|---|
| `claude_week_left`, `claude_fable_left` | number | % left, 0-100 |
| `claude_week_pace`, `claude_fable_pace` | number | % that would be left at an even pace (the tick) |
| `claude_reset_in`, `codex_reset_in` | string | time to the next reset, e.g. `16h 4m` or `2d 3h` |
| `claude_week_reset`, `claude_fable_reset` | string | reset time for NEXT UP on the older sleep screen, e.g. `Tue 09:00` |
| `codex_session_left`, `codex_week_left` | number | the pool: mean % left over the accounts |
| `codex_aN_session`, `codex_aN_week` (N = 1-4) | number | one account's % left; push only accounts that exist, each one is an arc |

**Models.** Up to five rows, most used first. The badge, chart and number take the
model family's colour; a row is dimmed while its model is idle.

| Key | Type | Meaning |
|---|---|---|
| `mN_name` (N = 1-5) | string | the name shown, e.g. `Opus 5.5`, `GPT-6.3 Astra` (about 18 characters fit) |
| `mN_family` | string | `opus`, `fable`, `sonnet`, `haiku`, `gpt` or `other` (badge and colour; `other` shows the name's first letter) |
| `mN_rate` | number | output tokens per second now; the sparkline is drawn from it |
| `mN_on` | string | `on` or `off` (dims the row) |
| `mN_today` | string | e.g. `1.2M today` |
| `tok_total` | number | tok/s over all models, in the section title |

Leave a row's keys out to hide it. If the order of the models changes, a row's
sparkline shows the previous model's last minute until it scrolls out.

## AGENTS

| Key | Type | Meaning |
|---|---|---|
| `agentN_title` (N = 1-4) | string | the thread's title |
| `agentN_where` | string | the line under it, e.g. `2 subagents · myapp · workstation` (cut at about 24 characters) |
| `agentN_status` | string | e.g. `Working`, `Needs input`, `Waiting`; for a finished row `Done 12m`, `Failed 3h` |
| `agentN_busy`, `agentN_input`, `agentN_wait`, `agentN_done` | bool | the status colour and ring: working, needs you, waiting, finished (a dimmed row) |
| `agents_active` | number | the count in the title (`2 active`); finished rows are not counted |
| `agents_more` | string | a line under the rows, e.g. `+2 more` |
| `agents_empty` | string | shown instead of the rows when nothing runs |

Push empty strings for unused rows. **WHILE YOU WERE AWAY** shows the newest pushed
`events` (their `text`, `detail` and time).

## Other values

| Key | Type | Meaning |
|---|---|---|
| `office_temp` | number | the temperature by the clock, °C |
| `pc_power_w` | number | wall power of the PC, W |
| `next_episode_show`, `next_episode` | string | e.g. `Starlight Courier` and `Sat 17:00` |

## Trying it without a feeder

Put values in a file and render a frame:

```bash
sensorpanel theme snapshot-native night-flight --external demo.json --demo-history -o out.png
sensorpanel theme snapshot-native night-flight --idle --external demo.json -o idle.png
sensorpanel theme snapshot-native night-flight --clip wave --clip-frame 24 -o wave.png
```

`demo.json` is a push body: `{"source": "demo", "values": {...}, "events": [...]}`.
Push the same file with `sensorpanel external push demo.json` to see it on the panel.

## Art

The backgrounds, idle screens, sprites and clips are rendered from the HTML pages in
`themes/night-flight/source/` (`night-flight.html` for Aviator,
`night-flight-wanderer.html` for Wanderer) by `scripts/render-night-flight`, which
needs Chrome. Section frames and static labels are part of the background art, so a
layout change means rendering the loop, the idle screen and then the clips again;
the script's header lists the steps. Runtime cost on the panel is about 0.7% of one
core between gestures and about 2.3% while one plays (see
[performance](performance.md)).
