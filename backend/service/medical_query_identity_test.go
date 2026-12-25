package service

import (
	"testing"
	"time"

	"medtrust-backend/model"
)

func TestEnrichPatientIdentityProfile_DoesNotFabricateDefaults(t *testing.T) {
	svc := &MedicalService{}

	// 1. Missing ID card must stay empty gender / zero age (not "男" / 38)
	uMissing := &model.User{Role: "patient", IDCard: ""}
	svc.enrichPatientIdentityProfile(uMissing)
	if uMissing.Gender != "" || uMissing.Age != 0 {
		t.Fatalf("missing IDCard fabricated identity: gender=%q age=%d", uMissing.Gender, uMissing.Age)
	}

	// 2. Non-18-digit ID card must stay empty gender / zero age
	uShort := &model.User{Role: "patient", IDCard: "1101011990"}
	svc.enrichPatientIdentityProfile(uShort)
	if uShort.Gender != "" || uShort.Age != 0 {
		t.Fatalf("short IDCard fabricated identity: gender=%q age=%d", uShort.Gender, uShort.Age)
	}

	// 3. Future birth year must yield Age=0 (not 35)
	uFuture := &model.User{Role: "patient", IDCard: "110101209901012315"}
	svc.enrichPatientIdentityProfile(uFuture)
	if uFuture.Age != 0 {
		t.Fatalf("future birth year fabricated age: got %d want 0", uFuture.Age)
	}
	if uFuture.Gender != "男" {
		t.Fatalf("expected gender '男' for odd digit 1, got %q", uFuture.Gender)
	}

	// 4. Non-digit gender character must yield empty gender (not bogus modulo)
	uBadGender := &model.User{Role: "patient", IDCard: "1101011990010123X5"}
	svc.enrichPatientIdentityProfile(uBadGender)
	if uBadGender.Gender != "" {
		t.Fatalf("non-digit gender char fabricated gender: got %q", uBadGender.Gender)
	}

	// 5. Valid 18-digit female ID card derives exact gender and birthday-adjusted age
	now := time.Now()
	uValid := &model.User{Role: "patient", IDCard: "330104199501012241"}
	svc.enrichPatientIdentityProfile(uValid)
	expectedAge := now.Year() - 1995
	if now.Month() == time.January && now.Day() < 1 {
		expectedAge--
	}
	if uValid.Gender != "女" || uValid.Age != expectedAge {
		t.Fatalf("valid IDCard mismatch: gender=%q age=%d (want 女, %d)", uValid.Gender, uValid.Age, expectedAge)
	}
}
