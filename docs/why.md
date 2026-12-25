# Why it is the way it is

You renovate, and a wall is open. A cable comes out of it, and it takes you an afternoon to find out where it goes. A year later the wall is closed and nobody remembers. This program is for that moment.

Some of its decisions look odd at first. These are the reasons.

## You bring your own AI

Measuring a house gives you hundreds of numbers. Entering hundreds of numbers into forms is where people give up.

A language model is good at exactly this part. You stand in the kitchen and say "370, 196, 370, 197". It repeats the values, you say yes, and they are stored. It can also read a photographed measuring sheet, or an old floor plan, and list the rooms.

That is why most buildings are meant to be made this way: through [MCP](https://modelcontextprotocol.io), an open protocol that lets an AI program use other programs. You can do without. Rooms, a simple roof, distribution boards and found lines can be entered in the browser, and a filled measuring sheet can be uploaded as a PDF.

## The program itself contains no AI

A language model that calculates a wall is guessing, and a guess looks just like a result. So the AI talks and types, and the program computes. The same input gives the same result, byte for byte.

The program also checks. When two values contradict each other, it says so and names the one it suspects, or the wall to measure again when nothing tells which value is wrong. A value far from the expected one is held back until somebody confirms it, whoever sent it.

## There is no chat, and that is on purpose

We could build a chat into the page. We decided against it.

- You probably have an AI already. A second one here would be one more thing to learn.
- Your conversations would lie in a second place: with us.
- Somebody would have to pay for it, or you would have to give us a key.
- We would choose the AI for you. That choice is yours, above all when your work or your conscience has rules about data.

**Be aware of what this means.** What the connected AI reads goes to the company that runs it, and its rules apply. On the server, an AI sees nothing until you connect it and tick the buildings it may read. Changing them is a separate permission. You can end the connection at any time, and every change it made can be undone.

If you have an AI that meets your data protection needs, connect that one. The server speaks MCP over HTTP and signs programs in with OAuth. A program that can do both should work, also with a model on your own computer. We have not tried it with a local model yet. [Tell us](https://github.com/layer87-labs/nosquare/issues/new/choose) if you do. What a program needs in detail is in [server.md](server.md#5-mcp).

On your own computer, without a server, there is no MCP. There an AI agent runs the commands of the program, and `nosquare skill install` gives it the instructions.

## Nothing is made up

An unknown depth is shown as unknown. It would be easy to write 60 cm there, because that is usual. Somebody would then dig to 50 cm with a clear conscience.

So every value says where it comes from, for example measured, read off a plan, or assumed. A room nobody has measured completely stays marked as such. It makes the model look less finished, and it lets you trust the rest.

## Your building is a folder of text files

You can read them without Nosquare. You can put them under version control, compare last year with today, and download them from the server at any time. A house stands for longer than most programs are maintained, and in ten years a text editor will still open them.

The program is open source, and you can [run the server yourself](self-hosting.md). Nobody has to rely on our instance staying.

## Plans and photos are not kept

An old floor plan carries names, an address and sometimes a signature. None of that is needed to know where a cable runs. The AI reads the plan on your side and is told to pass on only the building: rooms, openings, dimensions. The server has no place for photos or plans; if some are in an uploaded folder, it names them and leaves them out. A filled measuring sheet is read, and only its values are stored.

Text is harder. Whoever writes a name into a note has stored a name. The instructions for the AI tell it to leave such things out, but that is no guarantee, so read what you confirm.

## Simplicity first

Somebody stands in a half-finished room and wants to know what is behind the wall. Whatever does not help them is in the way.

So we say no to things that are useful to a few and make every page harder for everybody else. Nosquare will not become a CAD program. It estimates roughly where a house loses heat, but that is no energy calculation: it proves nothing, and there is no energy certificate. It does not calculate statics, and it has no opinion about your furniture. If you miss something, ask anyway: a good idea often has a simple form. How we decide what a page looks like is in [design.md](design.md).
