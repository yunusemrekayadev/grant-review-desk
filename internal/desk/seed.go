package desk

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"
)

const (
	demoCoordinator = "maya@example.test"
	demoReviewer    = "deniz@example.test"
	demoSecond      = "leila@example.test"
)

func (s *Store) Seed(ctx context.Context, password string) error {
	if len(password) < 12 || len(password) > 72 {
		return fmt.Errorf("DESK_DEMO_PASSWORD must be 12 to 72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return s.transaction(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(4190002)"); err != nil {
			return err
		}
		users := []struct{ email, name, role string }{
			{demoCoordinator, "Maya Bennett", "coordinator"}, {demoReviewer, "Deniz Kaya", "reviewer"}, {demoSecond, "Leila Morgan", "reviewer"},
		}
		ids := make([]string, len(users))
		for index, user := range users {
			if _, err := tx.Exec(ctx, `INSERT INTO users(email,name,password_hash,role) VALUES($1,$2,$3,$4) ON CONFLICT(email) DO NOTHING`, user.email, user.name, hash, user.role); err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND role=$2`, user.email, user.role).Scan(&ids[index]); err != nil {
				return err
			}
		}
		apps := []struct {
			title, titleTR, organization, category, summary, summaryTR, decision string
			amount                                                               int
			assigned, submitted                                                  int
		}{
			{"Neighborhood Learning Labs", "Mahalle Öğrenme Atölyeleri", "Open Door Learning", "education", "A network of after-school study rooms with peer mentoring and shared laptops.", "Akran desteği ve paylaşımlı bilgisayarlar sunan okul sonrası çalışma alanları ağı.", "", 480000, 2, 1},
			{"River Commons Restoration", "Dere Havzası Onarımı", "Watershed Collective", "environment", "A volunteer-led restoration plan for riverbanks, with public workshops on local biodiversity.", "Dere kenarlarını iyileştiren ve yerel biyolojik çeşitlilik üzerine atölyeler düzenleyen gönüllü programı.", "", 360000, 2, 2},
			{"Mobile Arts Studio", "Gezici Sanat Atölyesi", "Side Street Arts", "arts", "A mobile studio that brings weekend printmaking and illustration classes to underserved districts.", "Hafta sonu baskı ve illüstrasyon derslerini erişimi kısıtlı mahallelere götüren bir gezici atölye.", "", 210000, 0, 0},
			{"Community Food Exchange", "Mahalle Gıda Paylaşımı", "Common Table Network", "community", "A neighborhood food exchange with collection hubs and volunteer training.", "Toplama merkezleri ve gönüllü eğitimiyle mahalleler arasında gıda paylaşımı sağlayan bir girişim.", "", 275000, 1, 0},
			{"Accessible Reading Rooms", "Erişilebilir Okuma Odaları", "The Reading Circle", "education", "An accessibility retrofit and a lending programme for three community reading rooms.", "Üç mahalle okuma odasında erişilebilirlik iyileştirmesi ve ödünç alma programı.", "approved", 325000, 2, 2},
			{"Pollinator Garden Pilot", "Tozlayıcı Bahçesi Pilotu", "Urban Roots Initiative", "environment", "A small pilot for converting unused corners into native pollinator habitat.", "Kullanılmayan kent köşelerini yerli tozlayıcıların yaşam alanına dönüştüren küçük bir pilot.", "declined", 145000, 1, 1},
		}
		for i, application := range apps {
			appID := fmt.Sprintf("42900000-0000-4000-8000-%012d", i+1)
			at := time.Now().UTC().Add(time.Duration(-24*(i+1)) * time.Hour)
			var decided *time.Time
			note := ""
			if application.decision != "" {
				decided = &at
				note = "The panel recorded its decision after both the rubric and the programme criteria were reviewed."
			}
			inserted, err := tx.Exec(ctx, `INSERT INTO applications(id,title,title_tr,organization,category,amount,summary,summary_tr,created_at,decision,decision_note,decided_at)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12) ON CONFLICT(id) DO NOTHING`,
				appID, application.title, application.titleTR, application.organization, application.category, application.amount, application.summary, application.summaryTR, at, application.decision, note, decided)
			if err != nil {
				return err
			}
			if inserted.RowsAffected() == 0 {
				continue
			}
			if err = audit(ctx, tx, appID, ids[0], "application_created"); err != nil {
				return err
			}
			for r := 0; r < application.assigned; r++ {
				reviewer := ids[1+r]
				// The first application has one completed peer review and one open assignment.
				complete := r < application.submitted
				if i == 0 {
					complete = r == 1
				}
				if complete {
					_, err = tx.Exec(ctx, `INSERT INTO reviews(application_id,reviewer_id,impact,feasibility,budget,notes,submitted_at)
						VALUES($1,$2,5,4,4,'Clear delivery milestones and an achievable scope.',$3)`, appID, reviewer, at.Add(3*time.Hour))
				} else {
					_, err = tx.Exec(ctx, `INSERT INTO reviews(application_id,reviewer_id) VALUES($1,$2)`, appID, reviewer)
				}
				if err != nil {
					return err
				}
				if err = audit(ctx, tx, appID, ids[0], "reviewer_assigned"); err != nil {
					return err
				}
				if complete {
					if err = audit(ctx, tx, appID, reviewer, "review_submitted"); err != nil {
						return err
					}
				}
			}
			if application.decision != "" {
				if err = audit(ctx, tx, appID, ids[0], "decision_"+application.decision); err != nil {
					return err
				}
			}
		}
		return nil
	})
}
