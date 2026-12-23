# Live view with Home Assistant

```sh
nosquare view --live my-house
```

shows the building as your own Home Assistant sees it: which lamps are on, which windows and doors stand open, how warm each room is, whether a valve is open. It only looks. Nothing can be switched in the view.

Everything stays at home: the program on your computer asks Home Assistant, your browser asks the program. Token and address never reach the browser, the building, an exported file or a log. A Nosquare server has no such view and no way to ask a home.

## Set up

1. In Home Assistant open your profile, *Security*, and create a *long-lived access token*. Such a token has all rights of its user. Nosquare only reads with it, but whoever finds it can do more, so make one for a user without administrator rights and delete it when you no longer need it.
2. Write address and token into a file of your own, outside of the building:

   | System | File |
   |---|---|
   | Linux | `~/.config/nosquare/home-assistant.yaml` |
   | macOS | `~/Library/Application Support/nosquare/home-assistant.yaml` |
   | Windows | `%AppData%\nosquare\home-assistant.yaml` |

   ```yaml
   url: http://192.168.1.1:8123
   token: the-long-token
   ```

   On Linux and macOS only you may be able to read it: `chmod 600`. Another place: `--home-assistant <file>`. Or set `NOSQUARE_HOME_ASSISTANT_URL` and `NOSQUARE_HOME_ASSISTANT_TOKEN`.
3. Say which object is which entity, in `model/bindings/home-assistant.yaml` of the building:

   ```yaml
   bindings:
     - {target: "n-light-parlour-1", entity: "light.parlour_ceiling", role: "state"}
     - {target: "op-parlour-window-1", entity: "binary_sensor.parlour_window", role: "open"}
     - {target: "r-parlour", entity: "sensor.parlour_temperature", role: "temperature"}
     - {target: "n-ufh-parlour", entity: "climate.parlour", role: "setpoint"}
     - {target: "n-main-water-valve", entity: "valve.main_water", role: "open"}
   ```

| Role | Shown |
|---|---|
| `open` | window, door or valve is open or closed. The entity may be a `binary_sensor`, `cover`, `valve` or `switch` |
| `temperature` | temperature of a room or a device |
| `setpoint` | with a `climate` entity: what the thermostat measures and what it is set to. A room without a sensor of its own shows what its thermostats measure |
| `state` and anything else | lamps on or off, otherwise the state as text |

What Home Assistant does not know is shown as "no answer", never guessed. While states are shown, windows and doors without a binding are drawn closed: only orange ones are known to be open.

## Protection

- The page listens on `127.0.0.1` only and answers only its own page: other names of the computer, other web pages and frames are refused. Other people who are logged in on the same computer can open it while it runs.
- Without TLS (`http://`) the token is sent only to this computer and to private networks. Use `https://` for anything else.
- Redirects are not followed and no proxy is used, so the token goes to the address you wrote and nowhere else.
- Home Assistant answers with the states of all entities; the program keeps those that are bound and forgets the rest at once.
