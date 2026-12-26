// Tells the Finder how the installer's window looks: its size, the picture, and where the two icons are.
//   node window.mjs /Volumes/Workngn
// The app in it has the same name as the volume.
// The Finder keeps this in the file .DS_Store. We write that file ourselves, because asking the Finder to do it
// needs a permission from the person at the Mac, and opens windows on their screen.
import { execFileSync } from "node:child_process";
import { writeFileSync } from "node:fs";
import { basename, join } from "node:path";

const volume = process.argv[2];
const width = 660;
const height = 400;
const titleBar = 32;

/** Numbers of four bytes, with the largest byte first. */
const u32 = (...numbers) => {
	const all = Buffer.alloc(4 * numbers.length);
	numbers.forEach((one, i) => {
		all.writeUInt32BE(one >>> 0, 4 * i);
	});
	return all;
};

/** Texts, numbers, yes or no, and data as the system's own kind of list. */
function plist(values) {
	const value = (one) => {
		if (Buffer.isBuffer(one)) return `<data>${one.toString("base64")}</data>`;
		if (typeof one === "boolean") return one ? "<true/>" : "<false/>";
		if (typeof one === "number") return `<real>${one}</real>`;
		return `<string>${one}</string>`;
	};
	const lines = Object.entries(values).map(
		([key, one]) => `<key>${key}</key>${value(one)}`,
	);
	return execFileSync("plutil", ["-convert", "binary1", "-o", "-", "-"], {
		input: `<?xml version="1.0"?><plist version="1.0"><dict>${lines.join("")}</dict></plist>`,
	});
}

/**
 * How the system finds the picture again, also on another Mac: a "bookmark". The system also writes into it where
 * the image lies on the Mac that builds it. Nobody else should get that, so we take over only what is about the
 * image itself, piece by piece. All numbers in it begin with the smallest byte.
 */
function onlyTheImage(bookmark) {
	const begin = bookmark.readUInt32LE(12);
	const data = bookmark.subarray(begin);
	const keep = [
		0x1004,
		0x1005,
		0x1010,
		0x1040, // the picture: its path, its numbers, what it is, since when
		0x2002,
		0x2005,
		0x2010,
		0x2011,
		0x2012,
		0x2013,
		0x2020, // the image: its path, name, number, size, since when
		0xd010,
		0xf017, // how this was made, and the name of the picture
	];
	const small = (...numbers) => u32(...numbers).swap32();
	const pieces = [small(0)]; // the place of the list, see below
	let end = 4;
	const add = (piece) => {
		const at = end;
		const full = Buffer.concat([piece, Buffer.alloc(-piece.length & 3)]);
		pieces.push(full);
		end += full.length;
		return at;
	};
	const copy = (at) => {
		const size = data.readUInt32LE(at);
		const kind = data.readUInt32LE(at + 4);
		const value = data.subarray(at + 8, at + 8 + size);
		if (kind !== 0x601) return add(Buffer.concat([small(size, kind), value]));
		const parts = [];
		for (let i = 0; i < size; i += 4) parts.push(copy(value.readUInt32LE(i)));
		return add(small(size, kind, ...parts));
	};
	const list = data.readUInt32LE(0); // the first one. The others are about the Mac
	const entries = [];
	for (let i = 0; i < data.readUInt32LE(list + 16); i++) {
		const key = data.readUInt32LE(list + 20 + 12 * i);
		if (keep.includes(key))
			entries.push(key, copy(data.readUInt32LE(list + 24 + 12 * i)), 0);
	}
	if (entries.length !== 3 * keep.length)
		throw new Error("This system writes bookmarks in another way.");
	pieces[0] = small(end);
	add(
		small(12 + 4 * entries.length, 0xfffffffe, 1, 0, keep.length, ...entries),
	);
	const head = Buffer.from(bookmark.subarray(0, begin));
	head.writeUInt32LE(begin + end, 4);
	return Buffer.concat([head, ...pieces]);
}

const picture = onlyTheImage(
	Buffer.from(
		execFileSync("osascript", [
			"-l",
			"JavaScript",
			"-e",
			`ObjC.import("Foundation");
    function run([path]) {
      const data = $.NSURL.fileURLWithPath(path).bookmarkDataWithOptionsIncludingResourceValuesForKeysRelativeToURLError(3 << 9, $(), $(), null);
      return data.base64EncodedStringWithOptions(0).js;
    }`,
			join(volume, ".background/background.tiff"),
		]).toString(),
		"base64",
	),
);

const blob = (data) =>
	Buffer.concat([Buffer.from("blob"), u32(data.length), data]);
const place = (x, y) => blob(u32(x, y, 0xffffffff, 0xffff0000));

// Sorted by file, then by kind. "." is the window itself.
const records = [
	[
		".",
		"bwsp",
		blob(
			plist({
				WindowBounds: `{{200, 200}, {${width}, ${height + titleBar}}}`,
				ShowSidebar: false,
				ContainerShowSidebar: false,
				ShowToolbar: false,
				ShowStatusBar: false,
				ShowPathbar: false,
				ShowTabView: false,
			}),
		),
	],
	[".", "icvl", Buffer.from("typeicnv")], // icons, not a list
	[
		".",
		"icvp",
		blob(
			plist({
				viewOptionsVersion: 1,
				arrangeBy: "none",
				iconSize: 128,
				textSize: 13,
				gridSpacing: 100,
				gridOffsetX: 0,
				gridOffsetY: 0,
				labelOnBottom: true,
				showIconPreview: true,
				showItemInfo: false,
				backgroundType: 2,
				backgroundImageAlias: picture,
				backgroundColorRed: 1,
				backgroundColorGreen: 1,
				backgroundColorBlue: 1,
			}),
		),
	],
	[".", "pBBk", blob(picture)],
	[".", "vSrn", Buffer.concat([Buffer.from("long"), u32(1)])],
	["Applications", "Iloc", place(490, 170)],
	[`${basename(volume)}.app`, "Iloc", place(170, 170)],
];

const leaf = Buffer.concat([
	u32(0, records.length),
	...records.flatMap(([name, kind, data]) => [
		u32(name.length),
		Buffer.from(name, "utf16le").swap16(),
		Buffer.from(kind),
		data,
	]),
]);
const page = 4096;
if (leaf.length > page)
	throw new Error("The window's settings don't fit on one page.");

// The file is cut into blocks whose sizes are powers of two: 0 is the list of blocks, 1 says where the records
// begin, and 2 has the records. All places are counted from the fourth byte.
const blocks = [
	{ at: 2048, power: 11 },
	{ at: 32, power: 5 },
	{ at: page, power: 12 },
];
const list = Buffer.alloc(1024);
blocks.forEach(({ at, power }, i) => {
	list.writeUInt32BE(at | power, 4 * i);
});
// What is free: one block of each size that isn't taken above.
const free = Array.from({ length: 32 }, (_, power) =>
	(power >= 6 && power <= 10) || (power >= 13 && power <= 30)
		? u32(1, 2 ** power)
		: u32(0),
);
const index = Buffer.concat([
	u32(blocks.length, 0),
	list,
	u32(1),
	Buffer.from([4]),
	Buffer.from("DSDB"),
	u32(1),
	...free,
]);

const file = Buffer.alloc(4 + 2 * page);
u32(1).copy(file, 0);
Buffer.concat([
	Buffer.from("Bud1"),
	u32(blocks[0].at, 2 ** blocks[0].power, blocks[0].at),
]).copy(file, 4);
u32(2, 0, records.length, 1, page).copy(file, 4 + blocks[1].at);
index.copy(file, 4 + blocks[0].at);
leaf.copy(file, 4 + blocks[2].at);
writeFileSync(join(volume, ".DS_Store"), file);
