# Trying furniture in a room

The person says "bed on the left, wardrobe on the right, and turn it all round". You try it, look at the facts and answer.
Nothing is stored until the person wants one of the tries to stay. This is done with the tool `try_arrangement`; a building of
one single room is enough.

1. **See the room.** `try_arrangement` without `pieces`. It returns the corners, doors, windows, sockets and radiators, and the
   pieces that are there. x runs to the right and y up in the plan, in mm from its lower left; a place is the **middle** of a piece.
   `turn` is counter-clockwise: 0 has the back towards the lower edge, 90 towards the right, 180 the upper, 270 the left edge.
2. **Ask for missing sizes once**, all together: width, depth and height of the pieces the person names. Width runs along the back.
   What the person has not measured is written with `~` if they estimate it and left out if nobody knows. Do not take sizes from
   memory or from a shop on your own.
3. **Try.** One call holds everything: `id` for a piece that is there, `template` with x and y for a new one (`box` for anything
   without a template of its own), `without` for what should go. What you do not name stays where it is. For a piece at a wall the
   middle is half its depth away from the wall; at 90 and 270 degrees the width runs from bottom to top.
   The answer has two pictures: the room in 3D and the plan. **Show them.** `from` looks from another corner, `picture: "none"` saves
   them while you are still correcting a place. A name with (?) stands for a piece of which a size is not known.
4. **Read `facts` before you answer.** If something overlaps or reaches through a wall and the person did not ask for that, move it
   and try again. Tell the person the rest with its measures, such as a leaf that opens only halfway or a socket behind the wardrobe,
   and everything under `unknown`. Whether it looks good is up to the person. The widths of ways are no rule of a standard.
5. **Another idea** is another call. Several tries are not kept: name them in the conversation and repeat the call for the one that
   the person comes back to.
6. **Store** only the one the person chooses: `edit_model` with the operation `{op: "arrange", arrange: {room, pieces, without}}` and
   the same values, first without `confirm`, then with it after a yes. It is one version and can be undone in the browser. Pieces in
   `without` are marked as gone and keep their sizes; with their `id` they come back. `planned: true` marks a piece nobody has yet.

A door opens into a room only if somebody has recorded that. When `opens` is `unknown`, ask on which side the hinges are and
whether it opens into the room, and record it with `edit_model` (`set` the opening: `hinge`, the point of that edge, and `swing`, the id
of the room it opens into).
