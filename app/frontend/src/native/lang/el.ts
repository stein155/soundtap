// SPDX-License-Identifier: GPL-3.0-only
// SPDX-FileCopyrightText: 2026 SoundTap contributors

import type { AppKey } from '../appMessages';

const el: Record<AppKey, string> = {
  findingSpeakers: 'Αναζήτηση ηχείων',
  sameWifi: 'Τα ηχεία σε αυτό το δίκτυο Wi-Fi εμφανίζονται εδώ αυτόματα.',
  noSpeakersFound:
    'Δεν βρέθηκε τίποτα ακόμη. Είναι αυτό το τηλέφωνο στο ίδιο δίκτυο Wi-Fi με τα ηχεία σας;',
  addByAddress: 'Χειροκίνητη εισαγωγή διεύθυνσης',
  addressTitle: 'Ποια είναι η διεύθυνση του ηχείου σας;',
  addressText: 'Το router σας την εμφανίζει στις συνδεδεμένες συσκευές.',
  back: 'Πίσω',
  connect: 'Σύνδεση',
  notASpeaker: 'Κανένα ηχείο SoundTap δεν απαντά σε αυτή τη διεύθυνση.',
  welcomeTitle: 'Τα ηχεία SoundTouch σας, ξανά δικά σας',
  welcomeText:
    'Το SoundTap είναι νέο λογισμικό για ηχεία Bose SoundTouch. Συνεχίζουν να λειτουργούν, και χωρίς την Bose.',
  welcomeMusic: 'Ραδιόφωνο, Spotify και η δική σας μουσική',
  welcomeMusicText: 'Όλα από αυτή την εφαρμογή.',
  welcomeHome: 'Απλά στο σπίτι',
  welcomeHomeText:
    'Η εφαρμογή επικοινωνεί απευθείας με τα ηχεία σας στο δικό σας δίκτυο. Δεν χρειάζεται λογαριασμός.',
  welcomeEach: 'Ηχείο προς ηχείο',
  welcomeEachText: 'Εσείς επιλέγετε ποια ηχεία θα αποκτήσουν το SoundTap.',
  next: 'Επόμενο',
  permTitle: 'Εύρεση ηχείων στο δίκτυό σας',
  permText:
    'Για να βρεθούν τα ηχεία σας, το τηλέφωνο θα ζητήσει τώρα πρόσβαση σε συσκευές του τοπικού σας δικτύου. Επιλέξτε εκεί «Να επιτρέπεται».',
  permNote: 'Η εφαρμογή αναζητά μόνο ηχεία. Τίποτα δεν βγαίνει από το δίκτυό σας.',
  permGo: 'Συνέχεια',
  deniedTitle: 'Χωρίς πρόσβαση η εφαρμογή δεν βρίσκει ηχεία',
  deniedText:
    'Στις ρυθμίσεις του τηλεφώνου σας, επιτρέψτε στο SoundTap την πρόσβαση στο «Τοπικό δίκτυο» και επιστρέψτε.',
  openSettings: 'Άνοιγμα ρυθμίσεων',
  yourSpeakers: 'Τα ηχεία σας',
  searching: 'Αναζήτηση στο δίκτυο Wi-Fi σας…',
  withBose: 'Ακόμη με το λογισμικό της Bose',
  install: 'Εγκατάσταση',
  boseOnlyNote:
    'Κανένα ηχείο με SoundTap ακόμη. Εγκαταστήστε το SoundTap σε ένα ηχείο για να ξεκινήσετε.',
  notListed: 'Δεν βλέπετε το ηχείο σας;',
  opensAtOnce:
    'Αν η εφαρμογή βρει ηχείο με SoundTap, το ανοίγει αμέσως. Τα ηχεία με το λογισμικό της Bose μπορείτε στη συνέχεια να τα εγκαταστήσετε από τη λίστα ηχείων.',
};

export default el;
