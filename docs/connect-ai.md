# Connect your AI to Nosquare

Nosquare turns simple measurements into a 3D model and drawings of a building. If you connect the AI you already use, you can ask it about your building and let it do the typing: "Which breaker is the kitchen on?", "Enter these three measurements". Nosquare computes, the AI reads and writes. Nosquare itself contains no AI.

This page is about the server at [nosquare.layer87.de](https://nosquare.layer87.de). With a [server of your own](self-hosting.md) use its address instead. An AI on the web can only connect if the server can be reached from the internet, and some programs need the setting `NOSQUARE_MCP_REGISTRATION` ([running the server](operations.md)).

## What you need

- An account at Nosquare. An e-mail address is enough, and it is free. There is no password: every sign-in is a link or a code by e-mail.
- An AI that speaks MCP, such as Claude. It has to be able to connect to servers on the internet.
- A building. You can also let the AI create the first one.

## Connect

The address is

```text
https://nosquare.layer87.de/mcp
```

**Claude on the web, on the desktop or on the phone:** open [Connectors](https://claude.ai/customize/connectors), choose **Add**, then **Add custom connector**, and enter the address. Keep the sign-in that Claude detects. Then choose **Connect**. On Team and Enterprise plans an owner adds it in the settings of the organization; the members then only choose **Connect**.

**Claude Code:**

```sh
claude mcp add --transport http nosquare https://nosquare.layer87.de/mcp
```

Then type `/mcp` and sign in.

**Another program:** it needs MCP over streamable HTTP and OAuth with PKCE. Give it the address; it finds the rest by itself.

Nosquare then asks you to sign in, and shows a page on which you choose:

- **Which buildings** the AI may use. It cannot see the others.
- **Change:** without this tick it only reads. It can never change a building in which you are only a viewer.
- **Create new buildings:** only together with "Change".

## What you can ask

| You say | What happens |
|---|---|
| "Which breaker do I switch off for the kitchen? What else goes off with it?" | reads the distribution board as somebody recorded it |
| "What should I measure next? I have ten minutes." | names the measurements that improve the model most |
| "The wall from corner 1 to corner 2 in the study is 3.70 m. Enter that." | stores the value. If it is far from what was expected, you are asked first |
| "How many windows are on the ground floor, and how large are they?" | counts what is recorded, and says what is not |
| "Create a building and enter this floor plan." with a photo | the AI reads the photo, Nosquare makes the rooms. The AI shows them to you before they are stored |
| "Show me the house from the garden, with the planned solar panels." | shows a picture of the house, a storey or a room, and says what is planned and what is not known. It is a view and no basis for dimensions |
| "What would the bedroom look like with the bed on the other side?" | shows a picture and stores nothing |
| "Make me a floor plan to print." | gives you a link to a PDF |

## What the AI reads and writes

**It reads** what is recorded about the buildings you ticked: rooms, measurements, windows and doors, pipes and cables, distribution boards, the plot, plans, notes and the to-do list, and your role in it. That includes names of people somebody has typed in there. It does not see other buildings.

**It writes**, if you allow it: measurements, rooms, walls, openings, furniture, installations, plans, what is known about heat, distribution boards, lines that were found, and the to-do list. New measurements and new entries are stored at once, also a measurement that replaces an earlier one. If a value is far from what was expected, the AI has to ask first. For every other change of something that is there, it first gets a preview to show to you, and it is stored in a second step.

**It cannot** delete a building or a version, invite or remove people, or share a building. Every change is a version of its own, with the name of the program, and you can go back to every version that is still kept, in the browser or by asking the AI, which first shows you what that changes. Up to 500 are.

**Photos and plans** go to your AI, never to Nosquare. Only the rooms and dimensions that the AI reads from them get into the building. Leave out names and addresses.

What the AI reads goes to the company that runs it, and is processed under its terms. The [privacy notice](https://nosquare.layer87.de/en/privacy) says what Nosquare stores. There are also [terms of use](https://nosquare.layer87.de/en/terms).

## Limits

- Nosquare shows what somebody recorded. It does not prove that a cable is dead, that a wall is free or that you can dig somewhere. Measure, use a detector, ask the network operators. Work on electricity, gas, water and on what carries the house is for professionals.
- Heat loss, radio and the shade on solar panels are rough estimates.
- An AI can misread a number. Compare what it shows you with your paper before you agree.
- An account holds up to 10 buildings on nosquare.layer87.de. Versions per day are limited too.

## If something does not work

| What you see | What to do |
|---|---|
| The AI finds no building | On your [account page](https://nosquare.layer87.de/account), under "AI connections", choose the buildings |
| It says that it may only read | You have to be owner or editor of the building. If you are: End the connection on the account page, connect again and tick "Change" |
| It cannot create a building | The same, and tick "Create new buildings" as well |
| It says that somebody was faster | The building has changed in the meantime. Ask it to read again and repeat |
| It says that the access token is not valid any more | Connect again. A connection that nobody uses for 60 days ends by itself |
| No e-mail arrives for the sign-in | Look into the spam folder, and wait a few minutes before you ask for another one |

**End the connection:** on your account page, under "AI connections". It ends at once. Remove the connector in your AI as well.

## Help

Questions and mistakes: [open an issue](https://github.com/layer87-labs/nosquare/issues), without data of a real building, or write to the address in the [privacy notice](https://nosquare.layer87.de/en/privacy). Security problems: please [in private](../SECURITY.md).
