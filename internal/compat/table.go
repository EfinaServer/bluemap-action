package compat

// Source: https://api.github.com/repos/BlueMap-Minecraft/BlueMap/releases?per_page=100
// Use the CLI row for the Minecraft ceiling and assets[].name for the
// filename (the v5.5 notes capitalize BlueMap but its asset is lowercase).
// v5.0-v5.7 have no API digest. Their hashes were computed with shasum -a 256
// on each official CLI jar from assets[].browser_download_url. For v5.8 and
// later use assets[].digest. TestReleaseTable checks the trimmed fixtures.
var releases = []Release{
	{"5.0", "BlueMap-5.0-cli.jar", "26989b79fae9f905076de79f32475977d4ea62c9c6e349282a26b65aa526ece6", "1.20.6"},
	{"5.1", "BlueMap-5.1-cli.jar", "3fb37fbf26e843b6fc6310a9cbb603a6c48acd60a47016f6326169b701d7244a", "1.21"},
	{"5.2", "BlueMap-5.2-cli.jar", "e2f95df8d070cc1c5dc1b32db0abaabceea29a691b8781c1fffeb07635dac685", "1.21"},
	{"5.3", "BlueMap-5.3-cli.jar", "a0be9a36325f3caabc6306e9c6dd306aeec464b8abe907e93b6589659c8751f5", "1.21.1"},
	{"5.4", "bluemap-5.4-cli.jar", "c9c802628b77953764b9f25d3925ff3cc588d9f9c05b3f1fe48f48599a4aa69c", "1.21.3"},
	{"5.5", "bluemap-5.5-cli.jar", "766d962d60db6ebb1021f0fe81b453ade24d6d9af210781e8ec9319572ff23d1", "1.21.4"},
	{"5.6", "bluemap-5.6-cli.jar", "397698a1f26fe1aab4ab95de323b2bc6975b54497b910f50f740d72e3a8356c1", "1.21.4"},
	{"5.7", "bluemap-5.7-cli.jar", "f2e75960982baf86e2da68d162b01277c270528515656d6d66938b46069f008c", "1.21.5"},
	{"5.8", "bluemap-5.8-cli.jar", "f6c22ce3e60c8863e622e1c0043525fd05a3ca32b12c5778933c09f0f6303ec9", "1.21.6"},
	{"5.9", "bluemap-5.9-cli.jar", "46bb395bb5f877a4f9b896cdcb5d7d70527f3f0fb94b15c8b51e57cb7fc5f13d", "1.21.8"},
	{"5.10", "bluemap-5.10-cli.jar", "bf3e917977e0a96627c8540d060a9a58b674b0e26a1ce9857009eec1b6ce9860", "1.21.8"},
	{"5.11", "bluemap-5.11-cli.jar", "0e1b27bb0543bc86fb791e07b368ce4ee7d8db2b1df80c28d1bf3183ce2ab865", "1.21.8"},
	{"5.12", "bluemap-5.12-cli.jar", "93eb5222580e8fba3b6873dd2735d25b5cf1c76a59ebb4c1dda27816fed4d293", "1.21.10"},
	{"5.13", "bluemap-5.13-cli.jar", "3439ec94d27707a0a3c6beaa7a6f71457ef575d1cfd35e1c1b29c965d8850e91", "1.21.10"},
	{"5.14", "bluemap-5.14-cli.jar", "4804d1e93acf1bc66f64366d28905851146a4c10b118eb82693493fe592dcbe8", "1.21.11"},
	{"5.15", "bluemap-5.15-cli.jar", "839d15ff82ed1da1cd44c4edf8f2bf6537f84db7abd83e991c9bee01740b6852", "1.21.11"},
	{"5.16", "bluemap-5.16-cli.jar", "7940d561890373897f8f6be91a52e765461f40e5be4e1c4401004073ee0d2580", "1.21.11"},
	{"5.17", "bluemap-5.17-cli.jar", "49a1d324af7cb85c1153bbe24d086fd5e93ef6ffdb9ab7276b281ade137da55f", "26.1"},
	{"5.18", "bluemap-5.18-cli.jar", "84ccd6857f63f1094a0222417245eab80e2ab714f35d7257d3f7b3c04dfde5eb", "26.1"},
	{"5.19", "bluemap-5.19-cli.jar", "75fd4c2c3140b7453575629a666573581b2950dd5833c92f30152229fba60ca2", "26.1.1"},
	{"5.20", "bluemap-5.20-cli.jar", "b710cdfef1b8dbd0474f4f53ad207cb9086607c8abae6bef3975f8397dce482d", "26.1.2"},
	{"5.21", "bluemap-5.21-cli.jar", "b347fef1202563662a11f931ee52794d2cf1db207228edbcaa4a8a169be12b9d", "26.2"},
	{"5.22", "bluemap-5.22-cli.jar", "a2289d649f6a83e04cf222abcd3d4f2df4e32e61147015f921c05066f63eefb7", "26.2"},
	{"5.23", "bluemap-5.23-cli.jar", "ebdb33821b127505be94599555cb16bb9b46c8f70aa22283d314cdb829b47a54", "26.2"},
	{"5.24", "bluemap-5.24-cli.jar", "0a40c9ef7778358e3fcbeedd47bde05a8fc816f7208ff56f4151e9348be7252a", "26.3"},
	{"5.25", "bluemap-5.25-cli.jar", "bbdf579d7515ef3c365db18426e3bfa7fef0f14672ac151f91b37d243f3bc005", "26.3"},
	{"5.26", "bluemap-5.26-cli.jar", "3946686e4005ad17ed2b7ae334dbcc280722310f73de9be880d0dd305d885658", "26.3"},
	{"5.27", "bluemap-5.27-cli.jar", "d1ea3fab6ade4c88b30cf794f8082a1fe500f3a246957eb69caa94b6ee5d44ed", "26.3"},
	{"5.28", "bluemap-5.28-cli.jar", "c6868465f8f972a64a3f2acc32112cab8560339045747f81359bdea6959f7ac2", "26.3"},
	{"5.29", "bluemap-5.29-cli.jar", "e830767fa6364b52b9310fb598508ebde7eec5ebe8360a989e240d991af89a3a", "26.3"},
	{"5.30", "bluemap-5.30-cli.jar", "62d1ae6940995355b4fe85444806861f7905194bfe03d3fe947488c7634d241c", "26.4"},
	{"5.31", "bluemap-5.31-cli.jar", "e9aae0fbd58ab739e1e4e1f3f80fd26034d49ea5e807eddf5626cbe14651fa67", "26.4.1"},
}
