package usecase

import "testing"

func floatPtr(v float64) *float64 {
	return &v
}

func TestHitungPeringkatRute_KombinasiSkor(t *testing.T) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:   1,
				JarakMeter:  2000,
				DurasiDetik: 300,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(80),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:   2,
				JarakMeter:  2500,
				DurasiDetik: 400,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(80),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:   3,
				JarakMeter:  3500,
				DurasiDetik: 500,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(95),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if len(hasil.Rute) != 3 {
		t.Fatalf("diharapkan 3 rute, didapat %d", len(hasil.Rute))
	}

	// Rute 1 seharusnya menang karena skor gabungannya tertinggi.
	ruteTeratas := hasil.Rute[0]

	if ruteTeratas.NomorRute != 1 {
		t.Errorf(
			"diharapkan rute 1 menjadi peringkat pertama, didapat rute %d",
			ruteTeratas.NomorRute,
		)
	}

	if ruteTeratas.SkorAkhir == nil {
		t.Fatal("skor akhir rute pertama tidak boleh nil")
	}

	if *ruteTeratas.SkorAkhir != 88 {
		t.Errorf(
			"diharapkan skor akhir 88, didapat %.2f",
			*ruteTeratas.SkorAkhir,
		)
	}

	if !ruteTeratas.Direkomendasikan {
		t.Error("rute pertama seharusnya direkomendasikan")
	}

	if hasil.NomorRuteRekomendasi == nil ||
		*hasil.NomorRuteRekomendasi != 1 {
		t.Error("nomor rute rekomendasi seharusnya 1")
	}

	if hasil.StatusRekomendasi != "rekomendasi_simulasi" {
		t.Errorf(
			"diharapkan status rekomendasi_simulasi, didapat %s",
			hasil.StatusRekomendasi,
		)
	}
}

func TestHitungPeringkatRute_CakupanRendahTidakDirekomendasikan(
	t *testing.T,
) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:   1,
				JarakMeter:  1000,
				DurasiDetik: 100,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(100),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_rendah",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.Rute[0].SkorAkhir != nil {
		t.Error("rute dengan cakupan data rendah tidak boleh mendapat skor akhir")
	}

	if hasil.Rute[0].Direkomendasikan {
		t.Error("rute dengan cakupan data rendah tidak boleh direkomendasikan")
	}

	if hasil.NomorRuteRekomendasi != nil {
		t.Error("seharusnya tidak ada nomor rute rekomendasi")
	}

	if hasil.StatusRekomendasi != "belum_ada_rekomendasi" {
		t.Errorf(
			"diharapkan belum_ada_rekomendasi, didapat %s",
			hasil.StatusRekomendasi,
		)
	}
}

func TestHitungPeringkatRute_TanpaDataPenerangan(
	t *testing.T,
) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:   1,
				JarakMeter:  1000,
				DurasiDetik: 100,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  nil,
					StatusData:      "belum_terverifikasi",
					StatusPenilaian: "belum_ada_data_penerangan",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.Rute[0].SkorAkhir != nil {
		t.Error("skor akhir harus nil jika tidak ada data penerangan")
	}

	if hasil.Rute[0].Direkomendasikan {
		t.Error("rute tanpa data penerangan tidak boleh direkomendasikan")
	}

	if hasil.NomorRuteRekomendasi != nil {
		t.Error("seharusnya tidak ada rekomendasi")
	}
}

func TestHitungPeringkatRute_MelewatiRuteDenganJarakTidakValid(t *testing.T) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:   1,
				JarakMeter:  0,
				DurasiDetik: 100,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(100),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:   2,
				JarakMeter:  1500,
				DurasiDetik: 120,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(80),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.NomorRuteRekomendasi == nil {
		t.Fatal("seharusnya ada rekomendasi untuk rute yang valid")
	}

	if *hasil.NomorRuteRekomendasi != 2 {
		t.Errorf(
			"diharapkan rute 2 direkomendasikan, didapat rute %d",
			*hasil.NomorRuteRekomendasi,
		)
	}

	for _, rute := range hasil.Rute {
		if rute.NomorRute == 1 {
			if rute.SkorAkhir != nil {
				t.Error("rute dengan jarak nol tidak boleh memiliki skor akhir")
			}
			if rute.Direkomendasikan {
				t.Error("rute dengan jarak nol tidak boleh direkomendasikan")
			}
		}
	}
}

func TestHitungPeringkatRute_SemuaRuteTidakValid(t *testing.T) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:   1,
				JarakMeter:  0,
				DurasiDetik: 100,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(90),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:   2,
				JarakMeter:  1000,
				DurasiDetik: 0,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(80),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.NomorRuteRekomendasi != nil {
		t.Error("tidak boleh ada rekomendasi jika semua rute tidak valid")
	}

	if hasil.StatusRekomendasi != "belum_ada_rekomendasi" {
		t.Errorf(
			"diharapkan status belum_ada_rekomendasi, didapat %q",
			hasil.StatusRekomendasi,
		)
	}

	for _, rute := range hasil.Rute {
		if rute.SkorAkhir != nil {
			t.Errorf("rute %d tidak boleh memiliki skor akhir", rute.NomorRute)
		}
		if rute.Direkomendasikan {
			t.Errorf("rute %d tidak boleh direkomendasikan", rute.NomorRute)
		}
	}
}

func TestHitungPeringkatRute_DiLuarWilayahTidakDirekomendasikan(
	t *testing.T,
) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:     1,
				JarakMeter:    1000,
				DurasiDetik:   100,
				StatusWilayah: "di_luar_wilayah",
				DalamWilayah:  false,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(100),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:     2,
				JarakMeter:    1500,
				DurasiDetik:   150,
				StatusWilayah: "di_dalam_wilayah",
				DalamWilayah:  true,
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(80),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	for _, rute := range hasil.Rute {
		if rute.StatusWilayah == "di_luar_wilayah" {
			if rute.Direkomendasikan {
				t.Error("rute di luar wilayah tidak boleh direkomendasikan")
			}
			if rute.SkorAkhir != nil {
				t.Error("rute di luar wilayah tidak boleh mendapat skor akhir")
			}
		}
	}

	if hasil.NomorRuteRekomendasi == nil {
		t.Fatal("rute di dalam wilayah seharusnya dapat direkomendasikan")
	}

	if *hasil.NomorRuteRekomendasi != 2 {
		t.Errorf(
			"diharapkan rute 2 direkomendasikan, didapat rute %d",
			*hasil.NomorRuteRekomendasi,
		)
	}
}

func TestHitungPeringkatRute_SemuaRuteDiLuarWilayah(t *testing.T) {
	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:     1,
				JarakMeter:    1000,
				DurasiDetik:   100,
				DalamWilayah:  false,
				StatusWilayah: "di_luar_wilayah",
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(100),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
			{
				NomorRute:     2,
				JarakMeter:    1500,
				DurasiDetik:   150,
				DalamWilayah:  false,
				StatusWilayah: "di_luar_wilayah",
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  floatPtr(90),
					StatusData:      "simulasi",
					StatusPenilaian: "cakupan_data_memadai",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.NomorRuteRekomendasi != nil {
		t.Error("tidak boleh ada rekomendasi jika semua rute di luar wilayah")
	}

	if hasil.StatusRekomendasi != "belum_ada_rekomendasi" {
		t.Errorf(
			"diharapkan belum_ada_rekomendasi, didapat %q",
			hasil.StatusRekomendasi,
		)
	}

	for _, rute := range hasil.Rute {
		if rute.SkorAkhir != nil {
			t.Errorf(
				"rute %d di luar wilayah tidak boleh memiliki skor akhir",
				rute.NomorRute,
			)
		}

		if rute.Direkomendasikan {
			t.Errorf(
				"rute %d di luar wilayah tidak boleh direkomendasikan",
				rute.NomorRute,
			)
		}
	}
}

func TestHitungPeringkatRute_CakupanMemadaiDirekomendasikan(t *testing.T) {
	skorPeneranganA := 90.0
	skorPeneranganB := 80.0

	hasil := &HasilNavigasi{
		Rute: []RuteNavigasi{
			{
				NomorRute:     1,
				JarakMeter:    1000,
				DurasiDetik:   100,
				DalamWilayah:  true,
				StatusWilayah: "di_dalam_wilayah",
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  &skorPeneranganA,
					StatusPenilaian: "cakupan_data_memadai",
					StatusData:      "simulasi",
				},
			},
			{
				NomorRute:     2,
				JarakMeter:    1200,
				DurasiDetik:   120,
				DalamWilayah:  true,
				StatusWilayah: "di_dalam_wilayah",
				Penerangan: PenilaianPenerangan{
					SkorPenerangan:  &skorPeneranganB,
					StatusPenilaian: "cakupan_data_memadai",
					StatusData:      "simulasi",
				},
			},
		},
	}

	hitungPeringkatRute(hasil)

	if hasil.NomorRuteRekomendasi == nil {
		t.Fatal("seharusnya ada rute yang direkomendasikan")
	}

	if *hasil.NomorRuteRekomendasi != 1 {
		t.Errorf(
			"rute rekomendasi = %d, ingin 1",
			*hasil.NomorRuteRekomendasi,
		)
	}

	if !hasil.Rute[0].Direkomendasikan {
		t.Error("rute pertama seharusnya direkomendasikan")
	}

	if hasil.Rute[0].SkorAkhir == nil {
		t.Error("rute pertama seharusnya memiliki skor akhir")
	}

	if hasil.Rute[1].SkorAkhir == nil {
		t.Error("rute kedua yang layak juga seharusnya memiliki skor akhir")
	}
}

func TestBangunLangkahNavigasi_DariLegOSRM(t *testing.T) {
	legs := []LegOSRM{
		{
			Steps: []LangkahOSRM{
				{
					Distance: 100.126,
					Duration: 15.234,
					Name:     "",
					Ref:      "Jalan Utama",
					Maneuver: ManuverOSRM{
						Type:     "depart",
						Modifier: "straight",
						Location: []float64{108.440516, -6.463431},
					},
				},
				{
					Distance: 250.454,
					Duration: 30.555,
					Name:     "Jalan Kedua",
					Maneuver: ManuverOSRM{
						Type:     "turn",
						Modifier: "right",
						Location: []float64{108.441369, -6.463245},
					},
				},
				{
					Distance: 0,
					Duration: 0,
					Name:     "Jalan Kedua",
					Maneuver: ManuverOSRM{
						Type:     "arrive",
						Modifier: "straight",
						Location: []float64{108.4237, -6.467},
					},
				},
			},
		},
	}

	hasil := bangunLangkahNavigasi(legs)

	if len(hasil) != 3 {
		t.Fatalf("diharapkan 3 langkah, didapat %d", len(hasil))
	}

	if hasil[0].Urutan != 1 || hasil[1].Urutan != 2 || hasil[2].Urutan != 3 {
		t.Errorf("urutan langkah tidak sesuai: %+v", hasil)
	}

	if hasil[0].NamaJalan != "Jalan Utama" {
		t.Errorf("nama jalan fallback ref = %q, ingin Jalan Utama", hasil[0].NamaJalan)
	}

	if hasil[1].NamaJalan != "Jalan Kedua" {
		t.Errorf("nama jalan langkah kedua = %q", hasil[1].NamaJalan)
	}

	if hasil[0].JarakMulaiMeter != 0 {
		t.Errorf("jarak mulai langkah pertama = %.2f, ingin 0", hasil[0].JarakMulaiMeter)
	}
	if hasil[1].JarakMulaiMeter != 100.13 {
		t.Errorf("jarak mulai langkah kedua = %.2f, ingin 100.13", hasil[1].JarakMulaiMeter)
	}
	if hasil[2].JarakMulaiMeter != 350.58 {
		t.Errorf("jarak mulai langkah ketiga = %.2f, ingin 350.58", hasil[2].JarakMulaiMeter)
	}

	if hasil[1].JenisManuver != "turn" || hasil[1].Modifier != "right" {
		t.Errorf("manuver langkah kedua tidak sesuai: %+v", hasil[1])
	}

	if len(hasil[1].Koordinat) != 2 ||
		hasil[1].Koordinat[0] != 108.441369 ||
		hasil[1].Koordinat[1] != -6.463245 {
		t.Errorf("koordinat langkah kedua tidak sesuai: %+v", hasil[1].Koordinat)
	}
}

func TestBangunLangkahNavigasi_LegKosong(t *testing.T) {
	hasil := bangunLangkahNavigasi(nil)
	if hasil == nil {
		t.Fatal("hasil harus slice kosong non-nil")
	}
	if len(hasil) != 0 {
		t.Fatalf("diharapkan 0 langkah, didapat %d", len(hasil))
	}
}
