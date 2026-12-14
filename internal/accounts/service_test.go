package accounts

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/passwords"
)

// fakeSystemUsers stands in for the root service: it notes what it was asked, and on request it
// fails (no answer) or refuses (the answer is no).
type fakeSystemUsers struct {
	mutex          sync.Mutex
	asked          []string
	failCreate     bool
	refuseCreate   bool
	failDeleteOf   string
	refuseDeleteOf string
	// heldDeleteOf is refused as the root service refuses while the database server may hold
	// something under the username.
	heldDeleteOf string
	// duringCreate runs while the system user is being made, to look at the database at that moment.
	duringCreate func(username string)
	// duringDelete does the same while the system user is being removed.
	duringDelete func(username string)
}

var errRootService = errors.New("the root service cannot be reached")

// refusal is an error as rootapi.Client returns it when the root service answered no.
type refusal string

func (reason refusal) Error() string            { return string(reason) }
func (reason refusal) RootServiceRefused() bool { return true }

// heldRefusal is the refusal of delete_user while the database server may hold something under
// the username.
type heldRefusal struct{ refusal }

func (heldRefusal) DatabaseServerMayHold() bool { return true }

func (fake *fakeSystemUsers) CreateUser(ctx context.Context, username string) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.asked = append(fake.asked, "create "+username)
	if fake.duringCreate != nil {
		fake.duringCreate(username)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if fake.failCreate {
		return errRootService
	}
	if fake.refuseCreate {
		return refusal("the system already has a user of that name")
	}
	return nil
}

func (fake *fakeSystemUsers) DeleteUser(ctx context.Context, username string) error {
	fake.mutex.Lock()
	defer fake.mutex.Unlock()
	fake.asked = append(fake.asked, "delete "+username)
	if fake.duringDelete != nil {
		fake.duringDelete(username)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if fake.failDeleteOf == username {
		return errRootService
	}
	if fake.refuseDeleteOf == username {
		return refusal("that system user was not made by the panel")
	}
	if fake.heldDeleteOf == username {
		return heldRefusal{"exists"}
	}
	return nil
}

var testNow = time.Unix(1_800_000_000, 0)

func checkTestUsername(name string) error {
	if name == "root" {
		return errors.New("this name is reserved")
	}
	return nil
}

func newTestService(t *testing.T) (*Service, *Store, *fakeSystemUsers) {
	t.Helper()
	store := newTestStore(t)
	systemUsers := &fakeSystemUsers{}
	service := NewService(store, systemUsers, checkTestUsername, func() time.Time { return testNow })
	return service, store, systemUsers
}

// newPopulatedService has the accounts of rules_test.go in its store.
func newPopulatedService(t *testing.T) (*Service, *Store, *fakeSystemUsers) {
	t.Helper()
	service, store, systemUsers := newTestService(t)
	put(t, store, boss, second, hostco, webco, alice, bob, carol, dave)
	return service, store, systemUsers
}

func wantFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var fieldError *FieldError
	if !errors.As(err, &fieldError) {
		t.Fatalf("error %v, want a FieldError on %q", err, field)
	}
	if fieldError.Field != field {
		t.Fatalf("FieldError on %q (%s), want it on %q", fieldError.Field, fieldError.Message, field)
	}
}

func wantAsked(t *testing.T, systemUsers *fakeSystemUsers, want ...string) {
	t.Helper()
	if !slices.Equal(systemUsers.asked, want) {
		t.Fatalf("the root service was asked %v, want %v", systemUsers.asked, want)
	}
}

var validForm = NewAccount{Username: "erin", Email: "erin@example.com", Password: "a long password"}

func TestCreateFirstAdmin(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newTestService(t)
	systemUsers.duringCreate = func(username string) {
		if !get(t, store, username).NotFinished {
			t.Error("the account is not marked not finished while its system user is made")
		}
	}

	admin, err := service.CreateFirstAdmin(ctx, validForm)
	if err != nil {
		t.Fatal(err)
	}
	wantAsked(t, systemUsers, "create erin")
	stored := get(t, store, "erin")
	if admin.NotFinished || stored.NotFinished {
		t.Error("the first admin is still not finished")
	}
	if stored.Role != RoleAdmin || stored.Creator != "erin" || stored.Email != "erin@example.com" {
		t.Errorf("the first admin is %+v", stored)
	}
	if stored.Limits != UnlimitedLimits() || stored.PackageName != "" {
		t.Errorf("the first admin has limits %+v of package %q", stored.Limits, stored.PackageName)
	}
	if !stored.SessionsCountFrom.Equal(testNow) {
		t.Errorf("sessions count from %v, want the moment of creation", stored.SessionsCountFrom)
	}
	if !passwords.Verify(stored.PasswordHash, validForm.Password) {
		t.Error("the stored hash is not of the password")
	}

	other := NewAccount{Username: "frank", Email: "frank@example.com", Password: "a long password"}
	if _, err := service.CreateFirstAdmin(ctx, other); err != ErrAccountsExist {
		t.Errorf("a second first admin: %v, want ErrAccountsExist", err)
	}
	if exists(t, store, "frank") {
		t.Error("a second first admin was written")
	}
}

func TestCreateFirstAdminWhenTheRootServiceFails(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newTestService(t)
	systemUsers.failCreate = true

	_, err := service.CreateFirstAdmin(ctx, validForm)
	if !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	if has, _ := store.HasAccounts(ctx); has {
		t.Error("the row was not removed again, so first run is closed without an admin")
	}
}

func TestCreateRefusesWrongFields(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	if err := store.insertPackage(ctx, Package{Owner: "second", Kind: KindReseller, Name: "Second_only"}); err != nil {
		t.Fatal(err)
	}
	if err := store.insertPackage(ctx, Package{Owner: "boss", Kind: KindUser, Name: "For_users"}); err != nil {
		t.Fatal(err)
	}
	if err := store.insertPackage(ctx, Package{Owner: "boss", Kind: KindReseller, Name: "Gold"}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		change func(form *NewAccount)
		field  string
	}{
		{"a username the rule refuses", func(form *NewAccount) { form.Username = "root" }, FieldUsername},
		{"a username that is taken", func(form *NewAccount) { form.Username = "alice" }, FieldUsername},
		{"no e-mail address", func(form *NewAccount) { form.Email = "" }, FieldEmail},
		{"an e-mail address without a domain", func(form *NewAccount) { form.Email = "erin" }, FieldEmail},
		{"an e-mail address with a name around it", func(form *NewAccount) { form.Email = "Erin <erin@example.com>" }, FieldEmail},
		{"an e-mail address of 255 bytes", func(form *NewAccount) { form.Email = strings.Repeat("e", 243) + "@example.com" }, FieldEmail},
		{"a short password", func(form *NewAccount) { form.Password = "short" }, FieldPassword},
		{"no package", func(form *NewAccount) { form.PackageName = "" }, FieldPackage},
		{"a package that does not exist", func(form *NewAccount) { form.PackageName = "Nothing" }, FieldPackage},
		{"a package of another admin", func(form *NewAccount) { form.PackageName = "Second_only" }, FieldPackage},
		{"a package of the wrong kind", func(form *NewAccount) { form.PackageName = "For_users" }, FieldPackage},
	}
	for _, test := range tests {
		form := validForm
		form.PackageName = "Gold"
		test.change(&form)
		_, err := service.CreateReseller(ctx, boss, form)
		var fieldError *FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != test.field {
			t.Errorf("%s: error %v, want a FieldError on %s", test.name, err, test.field)
		}
	}
	if exists(t, store, "erin") {
		t.Error("a refused form wrote an account")
	}
	wantAsked(t, systemUsers)
}

func TestCreateFollowsTheRules(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)

	if _, err := service.CreateAdmin(ctx, hostco, validForm); err != ErrNotAllowed {
		t.Errorf("a reseller creating an admin: %v, want ErrNotAllowed", err)
	}
	if _, err := service.CreateReseller(ctx, hostco, validForm); err != ErrNotAllowed {
		t.Errorf("a reseller creating a reseller: %v, want ErrNotAllowed", err)
	}
	if _, err := service.CreateUser(ctx, alice, validForm); err != ErrNotAllowed {
		t.Errorf("a user creating a user: %v, want ErrNotAllowed", err)
	}
	if exists(t, store, "erin") {
		t.Error("a refused request wrote an account")
	}
	wantAsked(t, systemUsers)
}

func TestCreateAccounts(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	standard := Package{Owner: "hostco", Kind: KindUser, Name: "Standard", Limits: Limits{Domains: Limit{Value: 3}, SSL: true}}
	if err := store.insertPackage(ctx, standard); err != nil {
		t.Fatal(err)
	}
	systemUsers.duringCreate = func(username string) {
		if !get(t, store, username).NotFinished {
			t.Error("the account is not marked not finished while its system user is made")
		}
	}

	form := validForm
	form.PackageName = "Standard"
	user, err := service.CreateUser(ctx, hostco, form)
	if err != nil {
		t.Fatal(err)
	}
	stored := get(t, store, "erin")
	if user.NotFinished || stored.NotFinished {
		t.Error("the user is still not finished")
	}
	if stored.Role != RoleUser || stored.Creator != "hostco" {
		t.Errorf("the user has role %s and creator %s", stored.Role, stored.Creator)
	}
	if stored.Limits != standard.Limits || stored.PackageOwner != "hostco" || stored.PackageName != "Standard" {
		t.Errorf("the user has limits %+v of package %q of %q", stored.Limits, stored.PackageName, stored.PackageOwner)
	}

	// An admin needs no package, and one that is named is not read.
	adminForm := NewAccount{Username: "frank", Email: "frank@example.com", Password: "a long password", PackageName: "Standard"}
	if _, err := service.CreateAdmin(ctx, boss, adminForm); err != nil {
		t.Fatal(err)
	}
	admin := get(t, store, "frank")
	if admin.Role != RoleAdmin || admin.Creator != "boss" || admin.Limits != UnlimitedLimits() || admin.PackageName != "" {
		t.Errorf("the admin is %+v", admin)
	}
	wantAsked(t, systemUsers, "create erin", "create frank")
}

func TestCreateWhenTheRootServiceFails(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	systemUsers.failCreate = true

	_, err := service.CreateAdmin(ctx, boss, validForm)
	if !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	var fieldError *FieldError
	if errors.As(err, &fieldError) {
		t.Error("a failure of the root service is offered as something to fix in the form")
	}
	if exists(t, store, "erin") {
		t.Error("the row was not removed again")
	}
	// Without an answer the system user may exist, so the root service is asked to remove it.
	wantAsked(t, systemUsers, "create erin", "delete erin")
}

// The root service carries on once it has read the request, whatever becomes of the browser.
func TestCreateGoesOnWhenTheBrowserGoesAway(t *testing.T) {
	service, store, systemUsers := newPopulatedService(t)
	ctx, browserGoesAway := context.WithCancel(context.Background())
	systemUsers.duringCreate = func(string) { browserGoesAway() }

	if _, err := service.CreateAdmin(ctx, boss, validForm); err != nil {
		t.Fatal(err)
	}
	if get(t, store, "erin").NotFinished {
		t.Error("the account stayed marked not finished although its system user was made")
	}
	wantAsked(t, systemUsers, "create erin")
}

// No answer to the create and none to the delete that should undo it: the row must stay, marked,
// so that the next start removes the system user that may have been made.
func TestCreateWithoutAnAnswerKeepsTheMarkedRow(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	systemUsers.failCreate = true
	systemUsers.failDeleteOf = "erin"

	if _, err := service.CreateAdmin(ctx, boss, validForm); !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	if !get(t, store, "erin").NotFinished {
		t.Error("the row is not marked not finished")
	}
}

// A name the system already has passes the panel's own checks; only the root service knows better.
func TestCreateWhenTheRootServiceRefuses(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	systemUsers.refuseCreate = true

	_, err := service.CreateAdmin(ctx, boss, validForm)
	wantFieldError(t, err, FieldUsername)
	if !strings.Contains(err.Error(), "the system already has a user of that name") {
		t.Errorf("the message %q does not say why the root service refused", err)
	}
	if exists(t, store, "erin") {
		t.Error("the row was not removed again")
	}
	wantAsked(t, systemUsers, "create erin")
}

func TestClearNotFinished(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	notFinished := func(username string) Account {
		return Account{Username: username, Role: RoleUser, Creator: "hostco", NotFinished: true}
	}
	put(t, store, notFinished("erin"), notFinished("frank"))
	// The system has a user frank that the panel did not make.
	systemUsers.refuseDeleteOf = "frank"

	cleared, err := service.ClearNotFinished(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cleared, []string{"erin", "frank"}) {
		t.Errorf("cleared %v, want erin and frank", cleared)
	}
	wantAsked(t, systemUsers, "delete erin", "delete frank")
	if exists(t, store, "erin") || exists(t, store, "frank") {
		t.Error("a row of an account that was not finished is still there")
	}
	for _, username := range []string{"boss", "second", "hostco", "webco", "alice", "bob", "carol", "dave"} {
		if !exists(t, store, username) {
			t.Errorf("the finished account %s was removed", username)
		}
	}
}

// Without an answer of the root service nobody knows whether the system user exists, so the row stays.
func TestClearNotFinishedWhenTheRootServiceFails(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	put(t, store,
		Account{Username: "erin", Role: RoleUser, Creator: "hostco", NotFinished: true},
		Account{Username: "frank", Role: RoleUser, Creator: "hostco", NotFinished: true})
	systemUsers.failDeleteOf = "frank"

	cleared, err := service.ClearNotFinished(ctx)
	if !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	if !slices.Equal(cleared, []string{"erin"}) {
		t.Errorf("cleared %v, want erin only", cleared)
	}
	if !exists(t, store, "frank") {
		t.Error("the row went although the root service did not answer")
	}
}

// Rule: a refusal because the database server may still hold something of the name says nothing
// of who made the system user, so that row stays not finished for the next start; the others
// are cleared all the same.
func TestClearNotFinishedLeavesWhatTheDatabaseServerHolds(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	put(t, store,
		Account{Username: "erin", Role: RoleUser, Creator: "hostco", NotFinished: true},
		Account{Username: "frank", Role: RoleUser, Creator: "hostco", NotFinished: true})
	systemUsers.heldDeleteOf = "erin"

	cleared, err := service.ClearNotFinished(ctx)
	if !errors.Is(err, ErrStaysNotFinished) {
		t.Errorf("error %v, want ErrStaysNotFinished", err)
	}
	if !slices.Equal(cleared, []string{"frank"}) {
		t.Errorf("cleared %v, want frank only", cleared)
	}
	if !exists(t, store, "erin") || !get(t, store, "erin").NotFinished {
		t.Error("the account the database server holds something of is not left not finished")
	}

	systemUsers.heldDeleteOf = ""
	if cleared, err := service.ClearNotFinished(ctx); err != nil || !slices.Equal(cleared, []string{"erin"}) {
		t.Errorf("the next start cleared %v with error %v, want erin and none", cleared, err)
	}
}

// A panel that stops while the root service removes a system user must find the account marked,
// so that its next start clears it away. A refused delete leaves the account as it was.
func TestDeleteMarksTheAccountUntilTheRowIsGone(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	systemUsers.duringDelete = func(username string) {
		if !get(t, store, username).NotFinished {
			t.Errorf("%s was not marked while its system user was being removed", username)
		}
	}

	systemUsers.refuseDeleteOf = "alice"
	if err := service.Delete(ctx, hostco, LevelReseller, []string{"alice"}); !isRefusal(err) {
		t.Fatalf("error %v, want the root service's refusal", err)
	}
	if get(t, store, "alice").NotFinished {
		t.Error("a refused delete left the account marked not finished")
	}

	systemUsers.refuseDeleteOf = ""
	systemUsers.failDeleteOf = "alice"
	if err := service.Delete(ctx, hostco, LevelReseller, []string{"alice"}); !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	if !get(t, store, "alice").NotFinished {
		t.Error("a delete without an answer left the account looking finished")
	}

	systemUsers.failDeleteOf = ""
	if cleared, err := service.ClearNotFinished(ctx); err != nil || !slices.Equal(cleared, []string{"alice"}) {
		t.Fatalf("cleared %v with error %v, want alice and none", cleared, err)
	}
	if exists(t, store, "alice") {
		t.Error("the next start left the half-deleted account")
	}
}

// A crash during first run leaves one unfinished admin; clearing it opens first run again.
func TestClearNotFinishedOpensFirstRunAgain(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newTestService(t)
	put(t, store, Account{Username: "boss", Role: RoleAdmin, Creator: "boss", NotFinished: true})

	if _, err := service.ClearNotFinished(ctx); err != nil {
		t.Fatal(err)
	}
	hasAccounts, err := store.HasAccounts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if hasAccounts {
		t.Error("the unfinished first admin is still there")
	}
	if _, err := service.CreateFirstAdmin(ctx, validForm); err != nil {
		t.Errorf("first run after clearing: %v", err)
	}
}

func TestTwoCreatesOfOneNameAtOnce(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)

	results := make(chan error, 2)
	for _, creator := range []Account{boss, second} {
		go func() {
			_, err := service.CreateAdmin(ctx, creator, validForm)
			results <- err
		}()
	}
	first, other := <-results, <-results
	if first != nil {
		first, other = other, first
	}
	if first != nil {
		t.Fatalf("both creates failed: %v and %v", first, other)
	}
	wantFieldError(t, other, FieldUsername)
	wantAsked(t, systemUsers, "create erin")
	if get(t, store, "erin").NotFinished {
		t.Error("the account is not finished")
	}
}

func TestDeleteAResellerDeletesItsUsersFirst(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	if err := store.insertPackage(ctx, Package{Owner: "hostco", Kind: KindUser, Name: "Standard"}); err != nil {
		t.Fatal(err)
	}

	// alice is named as well; it goes once, as one of hostco's users.
	if err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco", "alice", "hostco"}); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, systemUsers, "delete alice", "delete bob", "delete hostco")
	for _, username := range []string{"alice", "bob", "hostco"} {
		if exists(t, store, username) {
			t.Errorf("%s is still there", username)
		}
	}
	if !exists(t, store, "carol") {
		t.Error("the user of another reseller was deleted")
	}
	if _, found, _ := store.findPackage(ctx, "hostco", KindUser, "Standard"); found {
		t.Error("the package of the deleted reseller is still there")
	}
}

// Rule: before an account's system user and row go, the rest of the panel lets go of it: users
// before their reseller, and each before the root service is asked. When that fails the account
// stays, and the same request again finishes the job.
func TestDeleteLetsTheRestOfThePanelGoFirst(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	failFor := "bob"
	var steps []string
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		steps = append(steps, "let go of "+username)
		if username == failFor {
			return errors.New("the addresses cannot be freed")
		}
		return nil
	})
	systemUsers.duringDelete = func(username string) { steps = append(steps, "delete "+username) }

	if err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"}); err == nil {
		t.Fatal("the delete went on although the rest of the panel did not let go")
	}
	if want := []string{"let go of alice", "delete alice", "let go of bob"}; !slices.Equal(steps, want) {
		t.Errorf("the steps were %v, want %v", steps, want)
	}
	if !exists(t, store, "bob") || !exists(t, store, "hostco") {
		t.Error("an account that was not let go of lost its row")
	}

	failFor, steps = "", nil
	if err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if want := []string{"let go of bob", "delete bob", "let go of hostco", "delete hostco"}; !slices.Equal(steps, want) {
		t.Errorf("the steps of the repeated delete were %v, want %v", steps, want)
	}
}

// Rule: every account a delete removes is checked before the first of them is touched, so a check
// that fails for the reseller's last user leaves its first user as it was too.
func TestDeleteChecksEveryAccountBeforeItsFirstStep(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	var steps []string
	service.CallToCheckDelete(func(ctx context.Context, username string) error {
		steps = append(steps, "check "+username)
		if username == "bob" {
			return &FieldError{Message: "bob cannot be deleted while the database server cannot be reached."}
		}
		return nil
	})
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		steps = append(steps, "let go of "+username)
		return nil
	})

	err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"})

	var fieldError *FieldError
	if !errors.As(err, &fieldError) {
		t.Fatalf("Delete answered %v, want the check's refusal", err)
	}
	if want := []string{"check alice", "check bob"}; !slices.Equal(steps, want) {
		t.Errorf("the steps were %v, want %v", steps, want)
	}
	wantAsked(t, systemUsers)
	for _, username := range []string{"alice", "bob", "hostco"} {
		if account := get(t, store, username); account.NotFinished {
			t.Errorf("the refused delete marked %s not finished", username)
		}
	}
}

// An account that was not finished when the panel stopped is let go of like a deleted one.
func TestClearNotFinishedLetsTheRestOfThePanelGo(t *testing.T) {
	service, store, _ := newPopulatedService(t)
	put(t, store, Account{Username: "erin", Role: RoleUser, Creator: "hostco", NotFinished: true})
	var letGo []string
	service.CallBeforeDelete(func(ctx context.Context, username string) error {
		letGo = append(letGo, username)
		return nil
	})
	if _, err := service.ClearNotFinished(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(letGo, []string{"erin"}) {
		t.Errorf("let go of %v, want erin", letGo)
	}
}

func TestDeleteWhenTheRootServiceFailsHalfway(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	systemUsers.failDeleteOf = "bob"

	err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"})
	if !errors.Is(err, errRootService) {
		t.Fatalf("error %v, want the root service's", err)
	}
	wantAsked(t, systemUsers, "delete alice", "delete bob")
	if exists(t, store, "alice") {
		t.Error("alice, whose system user is gone, still has a row")
	}
	if !exists(t, store, "bob") || !exists(t, store, "hostco") {
		t.Error("an account whose system user was not removed lost its row")
	}
	if !get(t, store, "bob").SessionsCountFrom.Equal(testNow) {
		t.Error("the sessions of bob were not ended before the root service was asked")
	}

	// The same request again finishes the job.
	systemUsers.failDeleteOf = ""
	systemUsers.asked = nil
	if err := service.Delete(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	wantAsked(t, systemUsers, "delete bob", "delete hostco")
	if exists(t, store, "bob") || exists(t, store, "hostco") {
		t.Error("the repeated delete left a row")
	}
}

func TestDeleteRefusesTheWholeRequest(t *testing.T) {
	ctx := context.Background()
	service, store, systemUsers := newPopulatedService(t)
	if err := store.insertPackage(ctx, Package{Owner: "second", Kind: KindReseller, Name: "Gold"}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		actor     Account
		level     Level
		usernames []string
	}{
		{"a reseller, its user and another reseller's user", hostco, LevelReseller, []string{"alice", "carol"}},
		{"a reseller, its user and a name that does not exist", hostco, LevelReseller, []string{"alice", "nobody"}},
		{"a reseller at Admin level", hostco, LevelAdmin, []string{"alice"}},
		{"an admin, a user and itself", boss, LevelAdmin, []string{"alice", "boss"}},
		{"a user and itself", alice, LevelUser, []string{"alice"}},
	}
	for _, test := range tests {
		if err := service.Delete(ctx, test.actor, test.level, test.usernames); err != ErrNotAllowed {
			t.Errorf("%s: error %v, want ErrNotAllowed", test.name, err)
		}
	}
	// An admin that still has accounts under it: second made webco.
	wantFieldError(t, service.Delete(ctx, boss, LevelAdmin, []string{"alice", "second"}), "")
	wantAsked(t, systemUsers)
	if !exists(t, store, "alice") {
		t.Error("a refused request deleted alice")
	}

	// An admin without accounts under it still cannot go while a reseller names one of its packages.
	if err := service.Delete(ctx, boss, LevelAdmin, []string{"webco"}); err != nil {
		t.Fatal(err)
	}
	if err := service.GivePackage(ctx, second, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	wantFieldError(t, service.Delete(ctx, boss, LevelAdmin, []string{"second"}), "")
	if err := service.SetLimits(ctx, boss, LevelAdmin, "hostco", LimitsForm{NameServers: "none"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, boss, LevelAdmin, []string{"second"}); err != nil {
		t.Errorf("an admin with nothing under it and no package in use: %v", err)
	}
}

// newServiceWithOneActiveAdmin has three admins of which only second is not suspended.
// third is returned as it was before it was suspended, the way a request that was already
// under way still holds it.
func newServiceWithOneActiveAdmin(t *testing.T) (service *Service, store *Store, third Account) {
	t.Helper()
	service, store, _ = newTestService(t)
	third = Account{Username: "third", Role: RoleAdmin, Creator: "boss"}
	put(t, store, boss, second, third)
	for _, username := range []string{"boss", "third"} {
		if err := store.setSuspended(context.Background(), username, true, testNow); err != nil {
			t.Fatal(err)
		}
	}
	return service, store, third
}

func TestDeleteLeavesAnAdminThatIsNotSuspended(t *testing.T) {
	ctx := context.Background()
	service, store, third := newServiceWithOneActiveAdmin(t)

	wantFieldError(t, service.Delete(ctx, third, LevelAdmin, []string{"second"}), "")
	if !exists(t, store, "second") {
		t.Error("the last admin that is not suspended was deleted")
	}
}

func TestSuspendLeavesAnAdminThatIsNotSuspended(t *testing.T) {
	ctx := context.Background()
	service, store, third := newServiceWithOneActiveAdmin(t)

	wantFieldError(t, service.Suspend(ctx, third, LevelAdmin, []string{"second"}), "")
	if get(t, store, "second").Suspended {
		t.Error("the last admin that is not suspended was suspended")
	}

	// Turning both marks around in one request leaves boss as the admin that is not suspended.
	if err := service.Suspend(ctx, third, LevelAdmin, []string{"second", "boss"}); err != nil {
		t.Fatal(err)
	}
	if !get(t, store, "second").Suspended || get(t, store, "boss").Suspended {
		t.Error("the marks of second and boss were not both turned around")
	}
}

func TestSuspendTurnsTheMarkAround(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	keptOut := func(username string) bool {
		account := get(t, store, username)
		creator, err := store.Creator(ctx, account)
		if err != nil {
			t.Fatal(err)
		}
		return KeptOut(account, creator)
	}

	if err := service.Suspend(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if hostco := get(t, store, "hostco"); !hostco.Suspended || !hostco.SessionsCountFrom.Equal(testNow) {
		t.Errorf("hostco: suspended %v, sessions count from %v", hostco.Suspended, hostco.SessionsCountFrom)
	}
	if !keptOut("alice") || keptOut("carol") {
		t.Error("exactly the users of the suspended reseller must be kept out")
	}

	// alice is suspended on its own while its reseller is, and stays out when the reseller comes back.
	if err := service.Suspend(ctx, boss, LevelAdmin, []string{"alice"}); err != nil {
		t.Fatal(err)
	}
	if err := service.Suspend(ctx, boss, LevelAdmin, []string{"hostco"}); err != nil {
		t.Fatal(err)
	}
	if keptOut("hostco") || keptOut("bob") {
		t.Error("the reseller and its other user are still kept out after it was unsuspended")
	}
	if !keptOut("alice") {
		t.Error("a user suspended on its own came back with its reseller")
	}

	// A reseller turns the mark of its own user around, twice named counts once.
	if err := service.Suspend(ctx, hostco, LevelReseller, []string{"alice", "alice"}); err != nil {
		t.Fatal(err)
	}
	if keptOut("alice") {
		t.Error("alice is still suspended")
	}
}

func TestSuspendRefusesTheWholeRequest(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)

	tests := []struct {
		name      string
		actor     Account
		level     Level
		usernames []string
	}{
		{"a reseller, its user and another reseller's user", hostco, LevelReseller, []string{"alice", "carol"}},
		{"a reseller and itself", hostco, LevelReseller, []string{"alice", "hostco"}},
		{"an admin, a user and itself", boss, LevelAdmin, []string{"alice", "boss"}},
		{"an admin at Reseller level and a reseller's user", boss, LevelReseller, []string{"alice"}},
		{"a name that does not exist", boss, LevelAdmin, []string{"alice", "nobody"}},
	}
	for _, test := range tests {
		if err := service.Suspend(ctx, test.actor, test.level, test.usernames); err != ErrNotAllowed {
			t.Errorf("%s: error %v, want ErrNotAllowed", test.name, err)
		}
	}
	if get(t, store, "alice").Suspended {
		t.Error("a refused request suspended alice")
	}
}

func TestSetSuspendedSetsTheMarkOutright(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)

	// Asked twice, the mark stays as asked: it is not turned around.
	for range 2 {
		if err := service.SetSuspended(ctx, boss, LevelAdmin, "hostco", true); err != nil {
			t.Fatal(err)
		}
		if !get(t, store, "hostco").Suspended {
			t.Fatal("hostco is not suspended after it was set suspended")
		}
	}
	for range 2 {
		if err := service.SetSuspended(ctx, boss, LevelAdmin, "hostco", false); err != nil {
			t.Fatal(err)
		}
		if get(t, store, "hostco").Suspended {
			t.Fatal("hostco is suspended after it was set not suspended")
		}
	}

	// The rules are those of the suspend button.
	for name, username := range map[string]string{"itself": "boss", "a name that does not exist": "nobody"} {
		if err := service.SetSuspended(ctx, boss, LevelAdmin, username, true); err != ErrNotAllowed {
			t.Errorf("an admin suspends %s: error %v, want ErrNotAllowed", name, err)
		}
	}
	if err := service.SetSuspended(ctx, hostco, LevelReseller, "carol", true); err != ErrNotAllowed {
		t.Errorf("a reseller suspends another reseller's user: error %v, want ErrNotAllowed", err)
	}
	if get(t, store, "carol").Suspended || get(t, store, "boss").Suspended {
		t.Error("a refused request suspended an account")
	}
}

func TestSetSuspendedLeavesAnAdminThatIsNotSuspended(t *testing.T) {
	ctx := context.Background()
	service, store, third := newServiceWithOneActiveAdmin(t)

	wantFieldError(t, service.SetSuspended(ctx, third, LevelAdmin, "second", true), "")
	if get(t, store, "second").Suspended {
		t.Error("the last admin that is not suspended was suspended")
	}
}

func TestSetPassword(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	good := NewPassword{Password: "a new long password", Repeat: "a new long password"}

	tests := []struct {
		name     string
		actor    Account
		level    Level
		username string
		password NewPassword
		field    string
	}{
		{"an admin and itself", boss, LevelAdmin, "boss", good, FieldUsername},
		{"a reseller and another reseller's user", hostco, LevelReseller, "carol", good, FieldUsername},
		{"a name that does not exist", boss, LevelAdmin, "nobody", good, FieldUsername},
		{"a short password", boss, LevelAdmin, "alice", NewPassword{Password: "short", Repeat: "short"}, FieldPassword},
		{"a repeat that differs", boss, LevelAdmin, "alice", NewPassword{Password: "a new long password", Repeat: "a new long passwort"}, FieldRepeatPassword},
	}
	for _, test := range tests {
		err := service.SetPassword(ctx, test.actor, test.level, test.username, test.password)
		var fieldError *FieldError
		if !errors.As(err, &fieldError) || fieldError.Field != test.field {
			t.Errorf("%s: error %v, want a FieldError on %s", test.name, err, test.field)
		}
	}
	if get(t, store, "alice").PasswordHash != hashOfPassword {
		t.Error("a refused request changed the password")
	}

	if err := service.SetPassword(ctx, hostco, LevelReseller, "alice", good); err != nil {
		t.Fatal(err)
	}
	alice := get(t, store, "alice")
	if !passwords.Verify(alice.PasswordHash, good.Password) {
		t.Error("the new password is not the stored one")
	}
	if !alice.SessionsCountFrom.Equal(testNow) {
		t.Error("the sessions of the account were not ended")
	}
}

func TestChangeOwnPassword(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	good := NewPassword{Password: "a new long password", Repeat: "a new long password"}

	wantFieldError(t, service.ChangeOwnPassword(ctx, alice, "not the password", good), FieldCurrentPassword)
	wantFieldError(t, service.ChangeOwnPassword(ctx, alice, "password", NewPassword{Password: "short", Repeat: "short"}), FieldPassword)
	if get(t, store, "alice").PasswordHash != hashOfPassword {
		t.Error("a refused request changed the password")
	}

	gone := Account{Username: "gone", Role: RoleUser, Creator: "hostco"}
	if err := service.ChangeOwnPassword(ctx, gone, "password", good); err != ErrNotAllowed {
		t.Errorf("an account that was deleted meanwhile: %v, want ErrNotAllowed", err)
	}

	if err := service.ChangeOwnPassword(ctx, alice, "password", good); err != nil {
		t.Fatal(err)
	}
	changed := get(t, store, "alice")
	if !passwords.Verify(changed.PasswordHash, good.Password) {
		t.Error("the new password is not the stored one")
	}
	if !changed.SessionsCountFrom.Equal(testNow) {
		t.Error("the sessions of the account were not ended")
	}
}

// Rule: the own e-mail address follows the rule of a new account's, and saving changes that
// account alone.
func TestSetOwnEmail(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	before := get(t, store, "alice")

	for _, refused := range []string{"", "alice", "Alice <alice@example.com>", "alice@example.com\nBcc: x@example.com", strings.Repeat("a", 250) + "@example.com"} {
		wantFieldError(t, service.SetOwnEmail(ctx, alice, refused), FieldEmail)
	}
	if get(t, store, "alice") != before {
		t.Error("a refused address changed the account")
	}

	hostcoBefore := get(t, store, "hostco")
	if err := service.SetOwnEmail(ctx, alice, "new@example.org"); err != nil {
		t.Fatal(err)
	}
	want := before
	want.Email = "new@example.org"
	if changed := get(t, store, "alice"); changed != want {
		t.Errorf("the account is %+v, want only its e-mail address changed", changed)
	}
	if get(t, store, "hostco") != hostcoBefore {
		t.Error("the address of another account changed")
	}
}

func TestSetPasswordOnServer(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)

	wantFieldError(t, service.SetPasswordOnServer(ctx, "nobody", "a new long password"), FieldUsername)
	wantFieldError(t, service.SetPasswordOnServer(ctx, "boss", "short"), FieldPassword)
	if err := service.SetPasswordOnServer(ctx, "boss", "a new long password"); err != nil {
		t.Fatal(err)
	}
	if !passwords.Verify(get(t, store, "boss").PasswordHash, "a new long password") {
		t.Error("the new password is not the stored one")
	}
}

func TestModify(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	gold := Package{Owner: "boss", Kind: KindReseller, Name: "Gold", Limits: Limits{Domains: Limit{Value: 10}, NameServers: NameServersNone}}
	standard := Package{Owner: "hostco", Kind: KindUser, Name: "Standard", Limits: Limits{Domains: Limit{Value: 1}}}
	for _, pkg := range []Package{gold, standard} {
		if err := store.insertPackage(ctx, pkg); err != nil {
			t.Fatal(err)
		}
	}

	if err := service.GivePackage(ctx, boss, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	if hostco := get(t, store, "hostco"); hostco.Limits != gold.Limits || hostco.PackageOwner != "boss" || hostco.PackageName != "Gold" {
		t.Errorf("hostco after the package was given: %+v", hostco)
	}
	if err := service.GivePackage(ctx, hostco, LevelReseller, "alice", "Standard"); err != nil {
		t.Fatal(err)
	}
	if alice := get(t, store, "alice"); alice.Limits != standard.Limits || alice.PackageName != "Standard" {
		t.Errorf("alice after the package was given: %+v", alice)
	}

	wantFieldError(t, service.GivePackage(ctx, boss, LevelAdmin, "hostco", ""), FieldPackage)
	wantFieldError(t, service.GivePackage(ctx, second, LevelAdmin, "hostco", "Gold"), FieldPackage)
	wantFieldError(t, service.GivePackage(ctx, hostco, LevelReseller, "alice", "Gold"), FieldPackage)
	refused := []struct {
		name     string
		actor    Account
		level    Level
		username string
	}{
		{"a reseller and another reseller's user", hostco, LevelReseller, "carol"},
		{"an admin and a reseller's user", boss, LevelAdmin, "alice"},
		{"an admin and an admin", boss, LevelAdmin, "second"},
		{"a name that does not exist", boss, LevelAdmin, "nobody"},
	}
	for _, test := range refused {
		if err := service.GivePackage(ctx, test.actor, test.level, test.username, "Gold"); err != ErrNotAllowed {
			t.Errorf("giving a package, %s: %v, want ErrNotAllowed", test.name, err)
		}
		if err := service.SetLimits(ctx, test.actor, test.level, test.username, LimitsForm{}); err != ErrNotAllowed {
			t.Errorf("setting limits, %s: %v, want ErrNotAllowed", test.name, err)
		}
	}

	byHand := LimitsForm{Domains: "25", IPs: "2", NameServers: "2-ips"}
	wantFieldError(t, service.SetLimits(ctx, boss, LevelAdmin, "hostco", LimitsForm{Domains: "many", NameServers: "none"}), FieldDomains)
	if err := service.SetLimits(ctx, boss, LevelAdmin, "hostco", byHand); err != nil {
		t.Fatal(err)
	}
	hostco := get(t, store, "hostco")
	if hostco.Limits.Domains != (Limit{Value: 25}) || hostco.Limits.IPs != (Limit{Value: 2}) || hostco.Limits.NameServers != NameServersTwoIPs {
		t.Errorf("the limits of hostco set by hand: %+v", hostco.Limits)
	}
	if hostco.PackageOwner != "" || hostco.PackageName != "" {
		t.Errorf("hostco still names package %q after its limits were set by hand", hostco.PackageName)
	}

	// For a user the reseller's fields of the form are not read.
	if err := service.SetLimits(ctx, hostco, LevelReseller, "alice", byHand); err != nil {
		t.Fatal(err)
	}
	if alice := get(t, store, "alice"); alice.Limits.Domains != (Limit{Value: 25}) || alice.Limits.IPs != (Limit{}) || alice.PackageName != "" {
		t.Errorf("alice after its limits were set by hand: %+v", alice)
	}
}

func TestPackages(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newPopulatedService(t)
	form := PackageForm{Name: "Gold", Limits: LimitsForm{Domains: "10", NameServers: "none"}}

	if _, err := service.AddPackage(ctx, hostco, KindReseller, form); err != ErrNotAllowed {
		t.Errorf("a reseller adding a reseller package: %v, want ErrNotAllowed", err)
	}
	if _, err := service.AddPackage(ctx, alice, KindUser, form); err != ErrNotAllowed {
		t.Errorf("a user adding a user package: %v, want ErrNotAllowed", err)
	}
	if _, err := service.Packages(ctx, alice, KindUser); err != ErrNotAllowed {
		t.Errorf("a user listing user packages: %v, want ErrNotAllowed", err)
	}
	_, err := service.AddPackage(ctx, boss, KindReseller, PackageForm{Name: "two words", Limits: form.Limits})
	wantFieldError(t, err, FieldPackageName)
	_, err = service.AddPackage(ctx, boss, KindReseller, PackageForm{Name: "Gold", Limits: LimitsForm{Domains: "x"}})
	wantFieldError(t, err, FieldDomains)

	added, err := service.AddPackage(ctx, boss, KindReseller, form)
	if err != nil {
		t.Fatal(err)
	}
	if added.Owner != "boss" || added.Kind != KindReseller || added.Limits.Domains != (Limit{Value: 10}) {
		t.Errorf("the added package is %+v", added)
	}
	_, err = service.AddPackage(ctx, boss, KindReseller, form)
	wantFieldError(t, err, FieldPackageName)
	// The same name is free for another kind and for another owner.
	if _, err := service.AddPackage(ctx, boss, KindUser, form); err != nil {
		t.Errorf("a user package named like a reseller package: %v", err)
	}
	if _, err := service.AddPackage(ctx, second, KindReseller, form); err != nil {
		t.Errorf("a package named like another admin's: %v", err)
	}
	if _, err := service.AddPackage(ctx, boss, KindReseller, PackageForm{Name: "Basic", Limits: form.Limits}); err != nil {
		t.Fatal(err)
	}

	listed, err := service.Packages(ctx, boss, KindReseller)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 || listed[0].Name != "Basic" || listed[1].Name != "Gold" {
		t.Errorf("the reseller packages of boss are %+v", listed)
	}

	// Gold is in use, so a request that names it deletes nothing, Basic included.
	if err := service.GivePackage(ctx, boss, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	wantFieldError(t, service.DeletePackages(ctx, boss, KindReseller, []string{"Basic", "Gold"}), "")
	if err := service.DeletePackages(ctx, boss, KindReseller, []string{"Basic", "Nothing"}); err != ErrNotAllowed {
		t.Errorf("deleting a package that does not exist: %v, want ErrNotAllowed", err)
	}
	if err := service.DeletePackages(ctx, second, KindReseller, []string{"Basic"}); err != ErrNotAllowed {
		t.Errorf("deleting another admin's package: %v, want ErrNotAllowed", err)
	}
	if listed, _ := service.Packages(ctx, boss, KindReseller); len(listed) != 2 {
		t.Errorf("a refused request deleted a package: %+v", listed)
	}

	if err := service.DeletePackages(ctx, boss, KindReseller, []string{"Basic"}); err != nil {
		t.Fatal(err)
	}
	if listed, _ := service.Packages(ctx, boss, KindReseller); len(listed) != 1 || listed[0].Name != "Gold" {
		t.Errorf("after deleting Basic the packages are %+v", listed)
	}
}

func TestEditPackage(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	limits := LimitsForm{Domains: "10", NameServers: "none"}
	for _, owner := range []Account{boss, second} {
		if _, err := service.AddPackage(ctx, owner, KindReseller, PackageForm{Name: "Gold", Limits: limits}); err != nil {
			t.Fatal(err)
		}
	}
	// A user package of the same owner and name, and a user on it: another kind is another package.
	if _, err := service.AddPackage(ctx, boss, KindUser, PackageForm{Name: "Gold", Limits: LimitsForm{Domains: "1"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.GivePackage(ctx, boss, LevelReseller, "dave", "Gold"); err != nil {
		t.Fatal(err)
	}
	if err := service.GivePackage(ctx, boss, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	if err := service.GivePackage(ctx, second, LevelAdmin, "webco", "Gold"); err != nil {
		t.Fatal(err)
	}
	domainsOf := func(username string) Limit { return get(t, store, username).Limits.Domains }
	domainsOfPackage := func(owner Account, kind PackageKind) Limit {
		pkg, err := service.Package(ctx, owner, kind, "Gold")
		if err != nil {
			t.Fatal(err)
		}
		return pkg.Limits.Domains
	}

	refused := []struct {
		name  string
		actor Account
		kind  PackageKind
		pkg   string
	}{
		{"a name the owner has no package of", boss, KindReseller, "Silver"},
		{"a name outside the rule", boss, KindReseller, "two words"},
		{"an empty name", boss, KindReseller, ""},
		{"a reseller and a reseller package", hostco, KindReseller, "Gold"},
		{"a reseller and a user package of its admin", hostco, KindUser, "Gold"},
		{"a user", alice, KindUser, "Gold"},
	}
	for _, test := range refused {
		if _, err := service.Package(ctx, test.actor, test.kind, test.pkg); err != ErrNotAllowed {
			t.Errorf("reading, %s: %v, want ErrNotAllowed", test.name, err)
		}
		if err := service.EditPackage(ctx, test.actor, test.kind, test.pkg, LimitsForm{Domains: "99", NameServers: "none"}); err != ErrNotAllowed {
			t.Errorf("editing, %s: %v, want ErrNotAllowed", test.name, err)
		}
	}
	wantFieldError(t, service.EditPackage(ctx, boss, KindReseller, "Gold", LimitsForm{Domains: "many", NameServers: "none"}), FieldDomains)
	wantFieldError(t, service.EditPackage(ctx, boss, KindReseller, "Gold", LimitsForm{Domains: "99"}), FieldNameServers)
	if domainsOfPackage(boss, KindReseller) != (Limit{Value: 10}) || domainsOf("hostco") != (Limit{Value: 10}) {
		t.Fatal("a refused edit changed the package or an account on it")
	}

	// alice names no package: its limits were set by hand to what the package has.
	if err := service.SetLimits(ctx, hostco, LevelReseller, "alice", LimitsForm{Domains: "10"}); err != nil {
		t.Fatal(err)
	}
	if err := service.EditPackage(ctx, boss, KindReseller, "Gold", LimitsForm{Domains: "99", SSH: true, NameServers: "3-ips"}); err != nil {
		t.Fatal(err)
	}
	if domainsOfPackage(boss, KindReseller) != (Limit{Value: 99}) {
		t.Error("the edited package does not have its new limits")
	}
	hostcoNow := get(t, store, "hostco")
	if hostcoNow.Limits.Domains != (Limit{Value: 99}) || !hostcoNow.Limits.SSH || hostcoNow.Limits.NameServers != NameServersThreeIPs {
		t.Errorf("the account on the edited package has the limits %+v", hostcoNow.Limits)
	}
	if hostcoNow.PackageOwner != "boss" || hostcoNow.PackageName != "Gold" {
		t.Errorf("the account names package %q of %q after the edit", hostcoNow.PackageName, hostcoNow.PackageOwner)
	}
	untouched := map[string]Limit{"webco": {Value: 10}, "dave": {Value: 1}, "alice": {Value: 10}}
	for username, want := range untouched {
		if got := domainsOf(username); got != want {
			t.Errorf("%s is not on the edited package and has %+v domains, want %+v", username, got, want)
		}
	}
	if domainsOfPackage(second, KindReseller) != (Limit{Value: 10}) || domainsOfPackage(boss, KindUser) != (Limit{Value: 1}) {
		t.Error("the edit changed a package of another owner or kind")
	}
}

// The package and the accounts on it change together or not at all.
func TestEditPackageIsOneTransaction(t *testing.T) {
	ctx := context.Background()
	service, store, _ := newPopulatedService(t)
	if _, err := service.AddPackage(ctx, boss, KindReseller, PackageForm{Name: "Gold", Limits: LimitsForm{Domains: "10", NameServers: "none"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.GivePackage(ctx, boss, LevelAdmin, "hostco", "Gold"); err != nil {
		t.Fatal(err)
	}
	// The second statement of the edit fails on this, after the first has changed the package.
	const refuseChange = `CREATE TRIGGER refuse_limits BEFORE UPDATE OF limits ON accounts
		BEGIN SELECT RAISE(ABORT, 'no new limits today'); END`
	if _, err := store.database.Exec(refuseChange); err != nil {
		t.Fatal(err)
	}

	err := service.EditPackage(ctx, boss, KindReseller, "Gold", LimitsForm{Domains: "99", NameServers: "none"})
	if err == nil {
		t.Fatal("the edit went through although the accounts could not be changed")
	}
	pkg, err := service.Package(ctx, boss, KindReseller, "Gold")
	if err != nil {
		t.Fatal(err)
	}
	if pkg.Limits.Domains != (Limit{Value: 10}) {
		t.Errorf("the package has %+v domains although its accounts kept theirs", pkg.Limits.Domains)
	}
}

func TestLists(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newPopulatedService(t)

	tests := []struct {
		name  string
		actor Account
		level Level
		role  Role
		want  string
	}{
		{"an admin lists admins", boss, LevelAdmin, RoleAdmin, "boss second"},
		{"an admin lists resellers", boss, LevelAdmin, RoleReseller, "hostco webco"},
		{"an admin lists all users", boss, LevelAdmin, RoleUser, "alice bob carol dave"},
		{"an admin at Reseller level lists its users", boss, LevelReseller, RoleUser, "dave"},
		{"a reseller lists its users", hostco, LevelReseller, RoleUser, "alice bob"},
		{"a reseller lists resellers", hostco, LevelReseller, RoleReseller, ""},
	}
	for _, test := range tests {
		listed, err := service.Accounts(ctx, test.actor, test.level, test.role)
		if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
		if got := joinNames(listed); got != test.want {
			t.Errorf("%s: %q, want %q", test.name, got, test.want)
		}
	}
	if _, err := service.Accounts(ctx, hostco, LevelAdmin, RoleUser); err != ErrNotAllowed {
		t.Errorf("a reseller listing at Admin level: %v, want ErrNotAllowed", err)
	}

	if account, err := service.Account(ctx, hostco, LevelReseller, "alice"); err != nil || account.Username != "alice" {
		t.Errorf("a reseller looking at its user: %v, %v", account.Username, err)
	}
	if _, err := service.Account(ctx, hostco, LevelReseller, "carol"); err != ErrNotAllowed {
		t.Errorf("a reseller looking at another reseller's user: %v, want ErrNotAllowed", err)
	}
	if _, err := service.Account(ctx, boss, LevelAdmin, "nobody"); err != ErrNotAllowed {
		t.Errorf("an admin looking at a name that does not exist: %v, want ErrNotAllowed", err)
	}
}
