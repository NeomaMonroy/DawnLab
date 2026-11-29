package main

import "strings"

var lineModels = []struct {
	first int
	names string
}{
	{12, "slime_a slime_b slime_c"},
	{15, "seed_a seed_b seed_c"},
	{18, "will_o_wisp_a will_o_wisp_b will_o_wisp_c d_will_o_wisp_a"},
	{22, "wolf_a wolf_b wolf_c"},
	{25, "ratman_a ratman_b ratman_c"},
	{28, "bee_a bee_b bee_c"},
	{31, "goblin_a goblin_b goblin_c"},
	{34, "armorrat_a armorrat_b armorrat_c"},
	{37, "yeti_a yeti_b yeti_c"},
	{40, "bat_a bat_b bat_c"},
	{43, "spider_a spider_b spider_c"},
	{46, "zombie_a zombie_b d_zombie_a d_zombie_b"},
	{50, "amaze_a amaze_b d_amaze_a d_amaze_b"},
	{54, "skeleton_a skeleton_b d_skeleton_a d_skeleton_b"},
	{58, "kobold_a kobold_b kobold_c"},
	{61, "ghost_a ghost_b ghost_c d_ghost_a"},
	{65, "harpy_a harpy_b harpy_c"},
	{68, "troll_a troll_b troll_c"},
	{71, "ghoul_a ghoul_b ghoul_c"},
	{74, "hobgoblin_a hobgoblin_b hobgoblin_c"},
	{77, "jellyfish_a jellyfish_b jellyfish_c"},
	{80, "lizardman_a lizardman_b ex_lizardman_a ex_lizardman_b"},
	{84, "hydra_a hydra_b hydra_c"},
	{87, "succubus_a succubus_b succubus_c"},
	{90, "salamander_a salamander_b salamander_c"},
	{93, "demon_a demon_b demon_c"},
	{96, "momonga_a momonga_b momonga_c"},
	{99, "mole_a mole_b mole_c"},
	{102, "chimera_p_a chimera_p_b chimera_p_c"},
	{105, "minotaur_a minotaur_b minotaur_c"},
	{108, "pixy_a pixy_b pixy_c"},
	{111, "wyvern_a wyvern_b ex_wyvern_a ex_wyvern_b"},
	{115, "ex_gryphon_a ex_gryphon_b ex_gryphon_c"},
	{118, "kerberos_a kerberos_b kerberos_c"},
	{121, "fl_sq_a fl_sq_b fl_sq_c"},
	{124, "grizzly_a grizzly_b grizzly_c"},
	{127, "manticore"},
	{128, "merman_a merman_b merman_c"},
	{131, "werwolf_a werwolf_b werwolf_c"},
	{134, "beetle_a beetle_b beetle_c"},
	{137, "d_lobster_a d_lobster_b d_lobster_c"},
	{140, "d_horn_a d_horn_b d_horn_c"},
	{143, "d_skull_a d_skull_b"},
	{145, "plant_a plant_b"},
	{147, "ardor_dragon"},
	{148, "shapeshifter shapeshifter shapeshifter shapeshifter shapeshifter shapeshifter"},
	{154, "basil brick calc chain doll cnmn grnt"},
	{161, "citrus creme gush kahlua marine mellow milky mousse"},
	{169, "baika boil burn cachet carmen cheer"},
	{175, "baloon bouquet coil gale gyro hide mach neroli peace"},
	{184, "kym_boss yume_boss yume_boss_b heitai heitai_b sand bortechino bortechino ice_queen runrock"},
	{194, "d_skull_a d_skull_b d_skull_a rock_boss rock_boss_r"},
	{199, "spade spade spade spade heart heart heart heart"},
	{207, "kerberos_c chimera_p chimera_p chimera_p"},
	{211, "troll_d troll_d troll_d troll_d troll_d last_boss starmigician"},
	{218, "smballb smballbl smballg smballp smballr smbally"},
	{224, "dullahan dullahan dullahan ratman seed_a gaikotu kerberos_a troll_d"},
}

func defaultModels() map[int]string {
	m := map[int]string{}
	for _, l := range lineModels {
		for i, n := range strings.Fields(l.names) {
			m[l.first+i] = n
		}
	}
	return m
}

func modelPath(folder string) string {
	return "model/btlchr/en/" + folder + "/" + folder + ".cbarc"
}
